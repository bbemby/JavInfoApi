package main

import (
	"bytes"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"sort"
	"sync"
	"time"
)

var apiMetrics = newRequestMetrics()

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
	fmt.Fprintf(&buf, "javinfoapi_build_info{version=%q} 1\n", buildVersion)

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
