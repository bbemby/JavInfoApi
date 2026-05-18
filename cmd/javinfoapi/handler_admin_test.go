package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAdminMigrationsEndpointRequiresSupplementAdminToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := newRouter(Config{SupplementAdminToken: "secret"})

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/migrations", nil)
	router.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusUnauthorized, response.Body.String())
	}
}

func TestAdminMigrationsEndpointRunsMigrations(t *testing.T) {
	gin.SetMode(gin.TestMode)
	original := runMigrationsForRequest
	defer func() { runMigrationsForRequest = original }()

	var observedDryRun bool
	var observedDir string
	runMigrationsForRequest = func(ctx context.Context, cfg Config, dir string, dryRun bool) error {
		observedDryRun = dryRun
		observedDir = dir
		return nil
	}

	router := newRouter(Config{SupplementAdminToken: "secret"})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/admin/migrations",
		strings.NewReader(`{"dry_run":true}`),
	)
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	if !observedDryRun {
		t.Fatal("dry_run request value was not passed to migration runner")
	}
	if observedDir != defaultMigrationsDir {
		t.Fatalf("dir = %q, want %q", observedDir, defaultMigrationsDir)
	}
	if !strings.Contains(response.Body.String(), `"ok":true`) {
		t.Fatalf("response body = %s, want ok true", response.Body.String())
	}
}
