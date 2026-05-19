package main

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestRequestObservabilityMiddlewareSetsAndPreservesRequestID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(requestObservabilityMiddleware(time.Hour))
	r.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Set(requestIDHeader, "client-request-id")
	r.ServeHTTP(w, req)
	if got := w.Header().Get(requestIDHeader); got != "client-request-id" {
		t.Fatalf("request id header = %q, want client-request-id", got)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if got := w.Header().Get(requestIDHeader); got == "" {
		t.Fatal("generated request id header is empty")
	}
}

func TestSanitizeRawQueryRedactsSensitiveKeys(t *testing.T) {
	got := sanitizeRawQuery("q=test&token=abc&password=pw&proxy_url=http%3A%2F%2Fproxy&X-Supplement-Admin-Token=secret&source=avbase")
	for _, forbidden := range []string{"abc", "pw", "http%3A", "secret"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("sanitized query %q still contains sensitive value %q", got, forbidden)
		}
	}
	for _, want := range []string{"q=test", "source=avbase", "token=%5Bredacted%5D", "password=%5Bredacted%5D", "proxy_url=%5Bredacted%5D"} {
		if !strings.Contains(got, want) {
			t.Fatalf("sanitized query %q missing %q", got, want)
		}
	}
}

func TestBuildQueryFingerprintRedactsValueBearingKeys(t *testing.T) {
	values := url.Values{
		"q":             {"real search"},
		"dvd_id":        {"ABC-123"},
		"actress_name":  {"Alice"},
		"include_total": {"0"},
		"page":          {"300"},
		"sort_by":       {"release_date:desc"},
		"token":         {"secret"},
	}
	got := buildQueryFingerprint(values)
	for _, forbidden := range []string{"real search", "ABC-123", "Alice", "secret"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("fingerprint %q contains raw value %q", got, forbidden)
		}
	}
	for _, want := range []string{"q=*", "dvd_id=*", "actress_name=*", "include_total=false", "page=300", "sort_by=release_date:desc", "token=*"} {
		if !strings.Contains(got, want) {
			t.Fatalf("fingerprint %q missing %q", got, want)
		}
	}
}

func TestShouldLogRequest(t *testing.T) {
	if !shouldLogRequest(http.StatusOK, time.Millisecond, 0) {
		t.Fatal("zero threshold should log every request")
	}
	if shouldLogRequest(http.StatusOK, time.Millisecond, time.Second) {
		t.Fatal("fast 200 request should not be logged when threshold is higher")
	}
	if !shouldLogRequest(http.StatusOK, time.Second, time.Millisecond) {
		t.Fatal("slow 200 request should be logged")
	}
	if !shouldLogRequest(http.StatusInternalServerError, time.Millisecond, time.Second) {
		t.Fatal("5xx request should be logged even when it is fast")
	}
}

func TestRequestLogEscapesControlCharacters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var buf bytes.Buffer
	oldWriter := log.Writer()
	oldFlags := log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	defer func() {
		log.SetOutput(oldWriter)
		log.SetFlags(oldFlags)
	}()

	r := gin.New()
	r.Use(requestObservabilityMiddleware(0))
	r.GET("/ping/*rest", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping/%0Aforged", nil))

	out := buf.String()
	if strings.Count(out, "\n") != 1 {
		t.Fatalf("log output should be a single entry, got %q", out)
	}
	if strings.Contains(out, "\nforged") || strings.Contains(out, "\rforged") {
		t.Fatalf("log output contains raw control characters: %q", out)
	}
}

func TestRequestMetricsPrometheusUsesRoutePattern(t *testing.T) {
	metrics := newRequestMetrics()
	metrics.Record(http.MethodGet, "/api/v1/videos/:content_id", http.StatusOK, 1500*time.Microsecond, nil)
	metrics.Record(http.MethodGet, "/api/v1/videos/:content_id", http.StatusOK, 2500*time.Microsecond, []string{"deep_pagination_use_cursor"})
	metrics.Record(http.MethodGet, "", http.StatusNotFound, time.Millisecond, nil)

	body := metrics.Prometheus(nil)
	for _, want := range []string{
		`javinfoapi_http_requests_total{method="GET",route="/api/v1/videos/:content_id",status="200"} 2`,
		`javinfoapi_http_request_duration_ms_sum{method="GET",route="/api/v1/videos/:content_id",status="200"} 3`,
		`javinfoapi_http_request_duration_ms_max{method="GET",route="/api/v1/videos/:content_id",status="200"} 2`,
		`javinfoapi_http_requests_total{method="GET",route="unmatched",status="404"} 1`,
		`javinfoapi_query_warnings_total{warning="deep_pagination_use_cursor"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "abc123") {
		t.Fatalf("metrics body should not contain concrete URL params:\n%s", body)
	}
}

func TestBuildVersionIsExposedInMetricsAndStatus(t *testing.T) {
	oldVersion := buildVersion
	buildVersion = "v9.9.9-test"
	defer func() { buildVersion = oldVersion }()

	body := newRequestMetrics().Prometheus(nil)
	if !strings.Contains(body, `javinfoapi_build_info{version="v9.9.9-test"} 1`) {
		t.Fatalf("metrics body missing build version:\n%s", body)
	}

	status := buildAPIStatus(context.Background(), nil)
	if status.Version != "v9.9.9-test" {
		t.Fatalf("status version = %q, want injected build version", status.Version)
	}
}

func TestMetricsHandlerOutputsPrometheusText(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldMetrics := apiMetrics
	apiMetrics = newRequestMetrics()
	defer func() { apiMetrics = oldMetrics }()

	r := gin.New()
	r.Use(requestObservabilityMiddleware(time.Hour))
	r.GET("/metrics", metricsHandler)
	r.GET("/ping/:id", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping/abc123", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("ping status = %d", w.Code)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("metrics status = %d", w.Code)
	}
	if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
		t.Fatalf("metrics content type = %q, want text/plain", got)
	}
	body := w.Body.String()
	if !strings.Contains(body, `route="/ping/:id"`) {
		t.Fatalf("metrics body missing route pattern:\n%s", body)
	}
}

func TestPprofRoutesAreOptIn(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("pprof status without registration = %d, want 404", w.Code)
	}

	r = gin.New()
	registerPprofRoutes(r, "")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("pprof status after registration = %d, want 200", w.Code)
	}
}

func TestBuildAPIStatusHandlesNilPool(t *testing.T) {
	status := buildAPIStatus(context.Background(), nil)
	if status.Status != "unhealthy" {
		t.Fatalf("status = %q, want unhealthy", status.Status)
	}
	if status.DB.Status != "unhealthy" || status.DB.Error == "" {
		t.Fatalf("db status = %+v, want unhealthy with error", status.DB)
	}
	if status.SupplementWorkers.WorkerCount != supplementJobWorkerCount {
		t.Fatalf("worker count = %d, want %d", status.SupplementWorkers.WorkerCount, supplementJobWorkerCount)
	}
}

func TestCollectSourceStatusSummaryIncludesKnownSources(t *testing.T) {
	summary := collectSourceStatusSummary()
	if summary.Total == 0 {
		t.Fatal("source status summary should include known sources")
	}
	if len(summary.RuntimeStatusCounts) == 0 {
		t.Fatalf("runtime status counts are empty: %+v", summary)
	}
	if summary.BudgetLocalLimit < summary.Total {
		t.Fatalf("budget local limit = %d, want at least total source count %d", summary.BudgetLocalLimit, summary.Total)
	}
}
