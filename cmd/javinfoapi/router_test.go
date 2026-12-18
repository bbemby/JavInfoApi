package main

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestNewRouterRegistersExpectedRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := newRouter(Config{})
	routes := map[string]bool{}
	for _, route := range router.Routes() {
		routes[route.Method+" "+route.Path] = true
	}

	expected := []string{
		"GET /health",
		"GET /api/v1/status",
		"GET /metrics",
		"PATCH /api/v1/config",
		"POST /api/v1/admin/migrations",
		"GET /api/v1/videos",
		"GET /api/v1/videos/search",
		"GET /api/v1/videos/:content_id",
		"GET /api/v1/videos/:content_id/magnets",
		"GET /api/v1/magnets",
		"POST /api/v1/magnets/batch",
		"GET /api/v1/magnets/javbus/status",
		"GET /api/v1/catalog/videos",
		"GET /api/v1/catalog/videos/:catalog_id",
		"POST /api/v1/videos/batch",
		"POST /api/v1/videos/lookup",
		"GET /api/v1/actresses",
		"GET /api/v1/actresses/:id",
		"GET /api/v1/actresses/:id/videos",
		"POST /api/v1/actresses/batch_videos",
		"POST /api/v1/supplement/actresses/:id/filmography",
		"POST /api/v1/supplement/actresses/:id/filmography/jobs",
		"GET /api/v1/supplement/actresses/:id/status",
		"GET /api/v1/supplement/actresses/:id/coverage",
		"POST /api/v1/supplement/actresses/:id/resolved/refresh",
		"POST /api/v1/supplement/movies/detail",
		"POST /api/v1/supplement/movies/detail/jobs",
		"POST /api/v1/supplement/movies/detail/jobs/batch",
		"POST /api/v1/supplement/avatars/gfriends/jobs",
		"GET /api/v1/supplement/jobs",
		"POST /api/v1/supplement/jobs/recover_stale",
		"GET /api/v1/supplement/jobs/:id",
		"POST /api/v1/supplement/jobs/:id/retry",
		"POST /api/v1/supplement/jobs/:id/cancel",
		"POST /api/v1/supplement/movies/:id/match",
		"POST /api/v1/supplement/movies/:id/ignore",
		"POST /api/v1/supplement/movies/:id/unmatch",
		"GET /api/v1/supplement/movies/:id/sources",
		"GET /api/v1/supplement/movies",
		"GET /api/v1/supplement/sources/health",
		"GET /api/v1/supplement/sources/budgets",
		"GET /api/v1/supplement/providers/smoke/runs",
		"POST /api/v1/supplement/providers/smoke",
		"POST /api/v1/supplement/sources/:source/pause",
		"POST /api/v1/supplement/sources/:source/resume",
		"POST /api/v1/supplement/sources/:source/check",
		"GET /api/v1/supplement/sources",
		"GET /api/v1/supplement/stats",
		"GET /api/v1/makers",
		"GET /api/v1/labels",
		"GET /api/v1/series",
		"GET /api/v1/categories",
		"GET /api/v1/categories/stats",
		"GET /api/v1/directors",
		"GET /api/v1/actors",
		"GET /api/v1/authors",
		"GET /api/v1/stats",
	}

	for _, route := range expected {
		if !routes[route] {
			t.Fatalf("route %s was not registered; routes = %+v", route, router.Routes())
		}
	}
	if len(routes) != len(expected) {
		t.Fatalf("route count = %d, want %d; routes = %+v", len(routes), len(expected), router.Routes())
	}
}

func TestNewRouterRegistersPprofWhenEnabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := newRouter(Config{EnablePprof: true, SupplementAdminToken: "secret"})
	routes := map[string]bool{}
	for _, route := range router.Routes() {
		routes[route.Method+" "+route.Path] = true
	}

	if !routes["GET /debug/pprof/"] {
		t.Fatalf("pprof index route was not registered: %+v", router.Routes())
	}
}
