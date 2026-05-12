package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestSupplementAdminMiddlewarePermitsWhenNoTokenConfigured(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(supplementAdminMiddleware(""))
	r.GET("/supplement", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/supplement", nil))

	if w.Code != http.StatusNoContent {
		t.Fatalf("expected request through without configured token, got status %d", w.Code)
	}
}

func TestManualSupplementMovieActionsRejectMalformedJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/movies/:id/match", manualMatchSupplementMovie)
	r.POST("/movies/:id/ignore", ignoreSupplementMovie)
	r.POST("/movies/:id/unmatch", unmatchSupplementMovie)

	for _, path := range []string{"/movies/1/match", "/movies/1/ignore", "/movies/1/unmatch"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{bad-json"))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d body = %s, want 400", path, w.Code, w.Body.String())
		}
	}
}

func TestSupplementAdminMiddlewareRequiresConfiguredToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(supplementAdminMiddleware("secret"))
	r.GET("/supplement", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/supplement", nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected missing token to be rejected, got status %d", w.Code)
	}
}

func TestSupplementAdminMiddlewareAcceptsBearerToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(supplementAdminMiddleware("secret"))
	r.GET("/supplement", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/supplement", nil)
	req.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("expected bearer token to be accepted, got status %d", w.Code)
	}
}

func TestSupplementMovieDetailRejectsUnsupportedSource(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/detail", supplementMovieDetail)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/detail?source=missing&source_movie_id=SIVR-438", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
	}
}

func TestSupplementMovieDetailRequiresSourceMovieID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/detail", supplementMovieDetail)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/detail?source=avbase", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
	}
}

func TestCreateSupplementMovieDetailJobRequiresSourceMovieID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/detail/jobs", createSupplementMovieDetailJob)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/detail/jobs?source=avbase", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
	}
}

func TestCreateSupplementMovieDetailJobRejectsUnsupportedSource(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/detail/jobs", createSupplementMovieDetailJob)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/detail/jobs?source=missing&source_movie_id=SIVR-438", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
	}
}

func TestCreateSupplementMovieDetailBatchJobsRejectsUnsupportedSource(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/detail/jobs/batch", createSupplementMovieDetailBatchJobs)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/detail/jobs/batch?source=missing", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
	}
}

func TestCreateSupplementMovieDetailBatchJobsRejectsExcessiveLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/detail/jobs/batch", createSupplementMovieDetailBatchJobs)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/detail/jobs/batch?source=avbase&limit=101", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
	}
}

func TestProviderSmokeSamplesFromRequestUsesDefaultSamples(t *testing.T) {
	samples, err := providerSmokeSamplesFromRequest(ProviderSmokeRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 4 {
		t.Fatalf("default smoke sample count = %d, want 4", len(samples))
	}
}

func TestProviderSmokeSamplesFromRequestFiltersDefaultSamplesBySource(t *testing.T) {
	samples, err := providerSmokeSamplesFromRequest(ProviderSmokeRequest{Source: fc2SourceName})
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 2 {
		t.Fatalf("fc2 smoke sample count = %d, want 2", len(samples))
	}
	for _, sample := range samples {
		if sample.Source != fc2SourceName {
			t.Fatalf("filtered sample source = %q, want fc2", sample.Source)
		}
	}
}

func TestProviderSmokeSamplesFromRequestRejectsInvalidSamples(t *testing.T) {
	cases := []ProviderSmokeRequest{
		{Source: "missing", SourceMovieID: "SIVR-438"},
		{Source: allSourceName, SourceMovieID: "SIVR-438"},
		{Samples: make([]ProviderSmokeSample, 21)},
	}
	for _, req := range cases {
		if _, err := providerSmokeSamplesFromRequest(req); err == nil {
			t.Fatalf("providerSmokeSamplesFromRequest(%+v) returned nil error", req)
		}
	}
}

func TestProviderSmokeRunLimitsAreClamped(t *testing.T) {
	if got := clampProviderSmokeRunListLimit(0); got != 10 {
		t.Fatalf("list limit 0 = %d, want 10", got)
	}
	if got := clampProviderSmokeRunListLimit(80); got != 50 {
		t.Fatalf("list limit 80 = %d, want 50", got)
	}
	if got := clampProviderSmokeRunRetentionLimit(0); got != providerSmokeRunRetentionLimit {
		t.Fatalf("retention limit 0 = %d, want default %d", got, providerSmokeRunRetentionLimit)
	}
	if got := clampProviderSmokeRunRetentionLimit(20); got != 20 {
		t.Fatalf("retention limit 20 = %d, want 20", got)
	}
}

func TestRunSupplementProviderSmokeRejectsMalformedJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/providers/smoke", runSupplementProviderSmoke)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/providers/smoke", strings.NewReader("{bad-json"))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
	}
}

func TestListProviderSmokeRunsRejectsUnsupportedSource(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/providers/smoke/runs", listSupplementProviderSmokeRuns)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/providers/smoke/runs?source=missing", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
	}
}

func TestIsRetryableSupplementJobAllowsFailedMovieDetail(t *testing.T) {
	for _, source := range []string{avbaseSourceName, fanzaSourceName, allSourceName} {
		sourceMovieID := "prestige:SIVR-438"
		job := SupplementJob{
			Source:        source,
			JobType:       "movie_detail",
			SourceMovieID: &sourceMovieID,
			Status:        "failed",
		}
		if !isRetryableSupplementJob(job) {
			t.Fatalf("expected failed %s movie_detail job to be retryable", source)
		}
	}
}

func TestIsRetryableSupplementJobRequiresFailedStatus(t *testing.T) {
	actressID := 123
	cases := []struct {
		status string
		want   bool
	}{
		{status: "queued", want: false},
		{status: "running", want: false},
		{status: "succeeded", want: false},
		{status: "failed", want: true},
	}
	for _, tc := range cases {
		job := SupplementJob{
			Source:         avbaseSourceName,
			JobType:        "actress_filmography",
			LocalActressID: &actressID,
			Status:         tc.status,
		}
		if got := isRetryableSupplementJob(job); got != tc.want {
			t.Fatalf("isRetryableSupplementJob(%q) = %v, want %v", tc.status, got, tc.want)
		}
	}
}

func TestSupplementJobStartResultSerializesExistingFlag(t *testing.T) {
	body, err := json.Marshal(SupplementJobStartResult{JobID: 99, Status: "running", Existing: true})
	if err != nil {
		t.Fatal(err)
	}

	var decoded map[string]interface{}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["existing"] != true {
		t.Fatalf("expected existing flag in JSON, got %s", string(body))
	}
}

func TestSupplementJobSerializesSourceMovieID(t *testing.T) {
	sourceMovieID := "prestige:SIVR-438"
	body, err := json.Marshal(SupplementJob{ID: 1, SourceMovieID: &sourceMovieID})
	if err != nil {
		t.Fatal(err)
	}

	var decoded map[string]interface{}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["source_movie_id"] != sourceMovieID {
		t.Fatalf("expected source_movie_id in JSON, got %s", string(body))
	}
}

func TestListSupplementSourcesReturnsCapabilities(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/sources", listSupplementSources)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/sources", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s, want 200", w.Code, w.Body.String())
	}
	var decoded []SupplementSourceCapability
	if err := json.Unmarshal(w.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded) == 0 {
		t.Fatal("expected source capabilities")
	}
	if decoded[0].Source != avbaseSourceName || !decoded[0].SupportsFilmography {
		t.Fatalf("first source = %+v, want avbase filmography", decoded[0])
	}
}

func TestGetSupplementMovieSourcesRejectsInvalidID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/movies/:id/sources", getSupplementMovieSources)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/movies/not-a-number/sources", nil))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
	}
}

func TestMovieDetailSeedIDFallsBackToCanonicalNumber(t *testing.T) {
	canonicalNumber := "UMD1010"
	if got := movieDetailSeedID(SupplementMovieSummary{CanonicalNumber: &canonicalNumber}); got != "UMD1010" {
		t.Fatalf("movieDetailSeedID = %q, want canonical number", got)
	}
}

func TestSupplementJobActionResultSerializesStatus(t *testing.T) {
	body, err := json.Marshal(SupplementJobActionResult{JobID: 99, Status: "failed"})
	if err != nil {
		t.Fatal(err)
	}

	var decoded map[string]interface{}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["status"] != "failed" {
		t.Fatalf("expected status in JSON, got %s", string(body))
	}
}

func TestSupplementJobIdleDelayUsesNextQueuedRunAt(t *testing.T) {
	now := time.Date(2026, 5, 11, 8, 0, 0, 0, time.UTC)
	next := now.Add(37 * time.Second)
	if got := supplementJobIdleDelay(now, &next); got != 37*time.Second {
		t.Fatalf("idle delay = %s, want 37s", got)
	}

	past := now.Add(-time.Second)
	if got := supplementJobIdleDelay(now, &past); got != 0 {
		t.Fatalf("past idle delay = %s, want immediate retry", got)
	}

	if got := supplementJobIdleDelay(now, nil); got != 5*time.Second {
		t.Fatalf("nil idle delay = %s, want fallback", got)
	}
}
