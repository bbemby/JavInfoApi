package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestResponseCacheTTLHitMissAndExpiry(t *testing.T) {
	cache := newResponseCache(time.Minute)
	now := time.Date(2026, 5, 12, 10, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return now }

	if _, ok := cache.Get("key"); ok {
		t.Fatal("empty cache returned hit")
	}
	cache.Set("key", http.StatusOK, "application/json", []byte(`{"ok":true}`))
	if entry, ok := cache.Get("key"); !ok || string(entry.body) != `{"ok":true}` {
		t.Fatalf("cache hit = %v entry = %+v, want stored body", ok, entry)
	}

	now = now.Add(2 * time.Minute)
	if _, ok := cache.Get("key"); ok {
		t.Fatal("expired cache entry returned hit")
	}
	hits, misses, entries := cache.Stats()
	if hits != 1 || misses != 2 || entries != 0 {
		t.Fatalf("cache stats hits=%d misses=%d entries=%d, want 1/2/0", hits, misses, entries)
	}
}

func TestCacheJSONBypassAndDoesNotStoreErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldCache := apiResponseCache
	apiResponseCache = newResponseCache(time.Minute)
	defer func() { apiResponseCache = oldCache }()

	calls := 0
	r := gin.New()
	r.GET("/cached", func(c *gin.Context) {
		cacheJSON(c, "test", func() (interface{}, int) {
			calls++
			return gin.H{"calls": calls}, http.StatusOK
		})
	})
	r.GET("/error", func(c *gin.Context) {
		cacheJSON(c, "error", func() (interface{}, int) {
			calls++
			return gin.H{"error": "boom"}, http.StatusInternalServerError
		})
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/cached", nil))
	if got := w.Header().Get(cacheStatusHeader); got != "miss" {
		t.Fatalf("first cache status = %q, want miss", got)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/cached", nil))
	if got := w.Header().Get(cacheStatusHeader); got != "hit" {
		t.Fatalf("second cache status = %q, want hit", got)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want cached handler to build once", calls)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/cached?cache=0", nil))
	if got := w.Header().Get(cacheStatusHeader); got != "bypass" {
		t.Fatalf("bypass cache status = %q, want bypass", got)
	}
	if calls != 2 {
		t.Fatalf("calls after bypass = %d, want 2", calls)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/error", nil))
	if got := w.Header().Get(cacheStatusHeader); got != "miss" {
		t.Fatalf("error cache status = %q, want miss", got)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/error", nil))
	if got := w.Header().Get(cacheStatusHeader); got != "miss" {
		t.Fatalf("second error cache status = %q, want miss because errors are not cached", got)
	}
}

func TestCacheMetricsPrometheus(t *testing.T) {
	oldCache := apiResponseCache
	apiResponseCache = newResponseCache(time.Minute)
	defer func() { apiResponseCache = oldCache }()

	apiResponseCache.Set("key", http.StatusOK, "application/json", []byte(`{"ok":true}`))
	_, _ = apiResponseCache.Get("key")
	_, _ = apiResponseCache.Get("missing")

	body := apiMetrics.Prometheus(nil)
	for _, want := range []string{
		"javinfoapi_cache_hits_total 1",
		"javinfoapi_cache_misses_total 1",
		"javinfoapi_cache_entries 1",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics body missing %q:\n%s", want, body)
		}
	}
}
