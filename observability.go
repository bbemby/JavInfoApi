package main

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/http/pprof"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

const requestIDHeader = "X-Request-ID"
const queryWarningHeader = "X-Query-Warning"

var requestIDCounter uint64
var apiMetrics = newRequestMetrics()

func requestObservabilityMiddleware(slowLogThreshold time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := strings.TrimSpace(c.GetHeader(requestIDHeader))
		if requestID == "" {
			requestID = newRequestID()
		}
		c.Header(requestIDHeader, requestID)
		c.Set("request_id", requestID)

		start := time.Now()
		c.Next()
		latency := time.Since(start)
		status := c.Writer.Status()
		warnings := queryWarnings(c)
		apiMetrics.Record(c.Request.Method, c.FullPath(), status, latency, warnings)

		if !shouldLogRequest(status, latency, slowLogThreshold) {
			return
		}

		log.Printf(
			"request method=%s path=%s fingerprint=%q warnings=%q status=%d latency_ms=%d client_ip=%s request_id=%s",
			c.Request.Method,
			c.Request.URL.Path,
			buildQueryFingerprint(c.Request.URL.Query()),
			strings.Join(warnings, ","),
			status,
			latency.Milliseconds(),
			c.ClientIP(),
			requestID,
		)
	}
}

func addQueryWarning(c *gin.Context, warning string) {
	warning = strings.TrimSpace(warning)
	if warning == "" {
		return
	}
	existing := queryWarnings(c)
	for _, item := range existing {
		if item == warning {
			return
		}
	}
	warnings := append(existing, warning)
	c.Set("query_warnings", warnings)
	c.Header(queryWarningHeader, strings.Join(warnings, ", "))
}

func queryWarnings(c *gin.Context) []string {
	if c == nil {
		return nil
	}
	raw, ok := c.Get("query_warnings")
	if !ok {
		return nil
	}
	warnings, _ := raw.([]string)
	return warnings
}

type requestMetrics struct {
	mu       sync.RWMutex
	requests map[requestMetricKey]*requestMetricBucket
	warnings map[string]int64
}

type requestMetricKey struct {
	Method string
	Route  string
	Status int
}

type requestMetricBucket struct {
	Count         int64
	DurationSumMS int64
	MaxDurationMS int64
}

func newRequestMetrics() *requestMetrics {
	return &requestMetrics{
		requests: map[requestMetricKey]*requestMetricBucket{},
		warnings: map[string]int64{},
	}
}

func (m *requestMetrics) Record(method, route string, status int, latency time.Duration, warnings []string) {
	if route == "" {
		route = "unmatched"
	}
	durationMS := latency.Milliseconds()
	m.mu.Lock()
	defer m.mu.Unlock()
	key := requestMetricKey{
		Method: method,
		Route:  route,
		Status: status,
	}
	bucket := m.requests[key]
	if bucket == nil {
		bucket = &requestMetricBucket{}
		m.requests[key] = bucket
	}
	bucket.Count++
	bucket.DurationSumMS += durationMS
	if durationMS > bucket.MaxDurationMS {
		bucket.MaxDurationMS = durationMS
	}
	for _, warning := range warnings {
		if warning != "" {
			m.warnings[warning]++
		}
	}
}

func (m *requestMetrics) Prometheus(pool *pgxpool.Pool) string {
	type sample struct {
		Key    requestMetricKey
		Bucket requestMetricBucket
	}

	m.mu.RLock()
	samples := make([]sample, 0, len(m.requests))
	for key, bucket := range m.requests {
		samples = append(samples, sample{Key: key, Bucket: *bucket})
	}
	warnings := make(map[string]int64, len(m.warnings))
	for warning, count := range m.warnings {
		warnings[warning] = count
	}
	m.mu.RUnlock()

	sort.Slice(samples, func(i, j int) bool {
		if samples[i].Key.Route != samples[j].Key.Route {
			return samples[i].Key.Route < samples[j].Key.Route
		}
		if samples[i].Key.Method != samples[j].Key.Method {
			return samples[i].Key.Method < samples[j].Key.Method
		}
		return samples[i].Key.Status < samples[j].Key.Status
	})

	var buf bytes.Buffer
	buf.WriteString("# HELP javinfoapi_http_requests_total Total HTTP requests by route, method, and status.\n")
	buf.WriteString("# TYPE javinfoapi_http_requests_total counter\n")
	for _, sample := range samples {
		fmt.Fprintf(&buf, "javinfoapi_http_requests_total{method=%q,route=%q,status=%q} %d\n",
			sample.Key.Method, sample.Key.Route, fmt.Sprintf("%d", sample.Key.Status), sample.Bucket.Count)
	}

	buf.WriteString("# HELP javinfoapi_http_request_duration_ms_sum Total HTTP request duration in milliseconds.\n")
	buf.WriteString("# TYPE javinfoapi_http_request_duration_ms_sum counter\n")
	for _, sample := range samples {
		fmt.Fprintf(&buf, "javinfoapi_http_request_duration_ms_sum{method=%q,route=%q,status=%q} %d\n",
			sample.Key.Method, sample.Key.Route, fmt.Sprintf("%d", sample.Key.Status), sample.Bucket.DurationSumMS)
	}

	buf.WriteString("# HELP javinfoapi_http_request_duration_ms_max Maximum observed HTTP request duration in milliseconds since process start.\n")
	buf.WriteString("# TYPE javinfoapi_http_request_duration_ms_max gauge\n")
	for _, sample := range samples {
		fmt.Fprintf(&buf, "javinfoapi_http_request_duration_ms_max{method=%q,route=%q,status=%q} %d\n",
			sample.Key.Method, sample.Key.Route, fmt.Sprintf("%d", sample.Key.Status), sample.Bucket.MaxDurationMS)
	}

	buf.WriteString("# HELP javinfoapi_build_info Static build information for this API process.\n")
	buf.WriteString("# TYPE javinfoapi_build_info gauge\n")
	buf.WriteString("javinfoapi_build_info{version=\"1.2.0\"} 1\n")

	writeWarningMetrics(&buf, warnings)
	writeCacheMetrics(&buf, apiResponseCache)
	writeDBPoolMetrics(&buf, pool)
	return buf.String()
}

func writeWarningMetrics(buf *bytes.Buffer, warnings map[string]int64) {
	keys := make([]string, 0, len(warnings))
	for key := range warnings {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	buf.WriteString("# HELP javinfoapi_query_warnings_total Total query budget warnings by warning type.\n")
	buf.WriteString("# TYPE javinfoapi_query_warnings_total counter\n")
	for _, key := range keys {
		fmt.Fprintf(buf, "javinfoapi_query_warnings_total{warning=%q} %d\n", key, warnings[key])
	}
}

func writeCacheMetrics(buf *bytes.Buffer, cache *responseCache) {
	if cache == nil {
		return
	}
	hits, misses, entries := cache.Stats()
	buf.WriteString("# HELP javinfoapi_cache_hits_total Total API response cache hits.\n")
	buf.WriteString("# TYPE javinfoapi_cache_hits_total counter\n")
	fmt.Fprintf(buf, "javinfoapi_cache_hits_total %d\n", hits)
	buf.WriteString("# HELP javinfoapi_cache_misses_total Total API response cache misses.\n")
	buf.WriteString("# TYPE javinfoapi_cache_misses_total counter\n")
	fmt.Fprintf(buf, "javinfoapi_cache_misses_total %d\n", misses)
	buf.WriteString("# HELP javinfoapi_cache_entries Current API response cache entries.\n")
	buf.WriteString("# TYPE javinfoapi_cache_entries gauge\n")
	fmt.Fprintf(buf, "javinfoapi_cache_entries %d\n", entries)
}

func writeDBPoolMetrics(buf *bytes.Buffer, pool *pgxpool.Pool) {
	if pool == nil {
		return
	}
	stat := pool.Stat()
	poolMetrics := []struct {
		Name  string
		Help  string
		Type  string
		Value int64
	}{
		{Name: "javinfoapi_db_pool_acquired_conns", Help: "Currently acquired PostgreSQL connections.", Type: "gauge", Value: int64(stat.AcquiredConns())},
		{Name: "javinfoapi_db_pool_idle_conns", Help: "Currently idle PostgreSQL connections.", Type: "gauge", Value: int64(stat.IdleConns())},
		{Name: "javinfoapi_db_pool_total_conns", Help: "Total PostgreSQL connections currently in the pool.", Type: "gauge", Value: int64(stat.TotalConns())},
		{Name: "javinfoapi_db_pool_max_conns", Help: "Maximum PostgreSQL pool size.", Type: "gauge", Value: int64(stat.MaxConns())},
		{Name: "javinfoapi_db_pool_constructing_conns", Help: "PostgreSQL connections currently being constructed.", Type: "gauge", Value: int64(stat.ConstructingConns())},
		{Name: "javinfoapi_db_pool_acquire_count", Help: "Cumulative successful PostgreSQL pool acquires.", Type: "counter", Value: stat.AcquireCount()},
		{Name: "javinfoapi_db_pool_acquire_duration_ms", Help: "Cumulative PostgreSQL pool acquire duration in milliseconds.", Type: "counter", Value: stat.AcquireDuration().Milliseconds()},
		{Name: "javinfoapi_db_pool_canceled_acquire_count", Help: "Cumulative canceled PostgreSQL pool acquires.", Type: "counter", Value: stat.CanceledAcquireCount()},
		{Name: "javinfoapi_db_pool_empty_acquire_count", Help: "Cumulative PostgreSQL pool acquires that waited because the pool was empty.", Type: "counter", Value: stat.EmptyAcquireCount()},
	}
	for _, metric := range poolMetrics {
		fmt.Fprintf(buf, "# HELP %s %s\n", metric.Name, metric.Help)
		fmt.Fprintf(buf, "# TYPE %s %s\n", metric.Name, metric.Type)
		fmt.Fprintf(buf, "%s %d\n", metric.Name, metric.Value)
	}
}

func metricsHandler(c *gin.Context) {
	c.Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8", []byte(apiMetrics.Prometheus(pool)))
}

func registerPprofRoutes(r gin.IRouter, adminToken string) {
	group := r.Group("/debug/pprof")
	group.Use(supplementAdminMiddleware(adminToken))
	group.GET("/", gin.WrapF(pprof.Index))
	group.GET("/cmdline", gin.WrapF(pprof.Cmdline))
	group.GET("/profile", gin.WrapF(pprof.Profile))
	group.POST("/symbol", gin.WrapF(pprof.Symbol))
	group.GET("/symbol", gin.WrapF(pprof.Symbol))
	group.GET("/trace", gin.WrapF(pprof.Trace))
	group.GET("/:profile", gin.WrapF(pprof.Index))
}

func shouldLogRequest(status int, latency, slowLogThreshold time.Duration) bool {
	if status >= http.StatusInternalServerError {
		return true
	}
	if slowLogThreshold <= 0 {
		return true
	}
	return latency >= slowLogThreshold
}

func newRequestID() string {
	counter := atomic.AddUint64(&requestIDCounter, 1)
	return fmt.Sprintf("%d-%06d", time.Now().UTC().UnixNano(), counter%1000000)
}

func sanitizeRawQuery(raw string) string {
	if raw == "" {
		return ""
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return "[invalid_query]"
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	sanitized := url.Values{}
	for _, key := range keys {
		if isSensitiveQueryKey(key) {
			sanitized[key] = []string{"[redacted]"}
			continue
		}
		sanitized[key] = values[key]
	}
	return sanitized.Encode()
}

func buildQueryFingerprint(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		normalized := strings.ToLower(key)
		if isSensitiveQueryKey(key) || isValueBearingQueryKey(normalized) {
			parts = append(parts, key+"=*")
			continue
		}
		copied := append([]string(nil), values[key]...)
		sort.Strings(copied)
		for i, value := range copied {
			copied[i] = fingerprintQueryValue(normalized, value)
		}
		parts = append(parts, key+"="+strings.Join(copied, "|"))
	}
	return strings.Join(parts, "&")
}

func isValueBearingQueryKey(key string) bool {
	switch key {
	case "q", "content_id", "dvd_id", "maker_name", "series_name", "actress_name", "category_name", "label_name", "cursor":
		return true
	default:
		return false
	}
}

func fingerprintQueryValue(key, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "empty"
	}
	switch key {
	case "include_total", "random":
		if parsed, ok := parseBoolFingerprint(value); ok {
			return parsed
		}
	case "page", "page_size":
		return value
	case "year", "year_from", "year_to", "runtime_min", "runtime_max", "maker_id", "series_id", "actress_id", "category_id", "label_id", "site_id":
		return "set"
	case "release_date_from", "release_date_to":
		return "date"
	case "sort_by":
		return fingerprintSortValue(value)
	case "service_code":
		return "set"
	}
	return "set"
}

func parseBoolFingerprint(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "t", "yes", "y", "on":
		return "true", true
	case "0", "false", "f", "no", "n", "off":
		return "false", true
	default:
		return "invalid", false
	}
}

func fingerprintSortValue(value string) string {
	parts, err := parseSortParts(value)
	if err != nil || len(parts) == 0 {
		return "invalid"
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		out = append(out, part.field+":"+strings.ToLower(part.dir))
	}
	return strings.Join(out, ",")
}

func isSensitiveQueryKey(key string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", "_"), ".", "_"))
	switch normalized {
	case "token", "access_token", "authorization", "auth", "password", "proxy_url", "supplement_admin_token", "x_supplement_admin_token":
		return true
	default:
		return strings.Contains(normalized, "secret") || strings.HasSuffix(normalized, "_token")
	}
}
