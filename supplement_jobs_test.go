package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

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

func TestIsRetryableSupplementJobAllowsFailedMovieDetail(t *testing.T) {
	sourceMovieID := "prestige:SIVR-438"
	job := SupplementJob{
		Source:        avbaseSourceName,
		JobType:       "movie_detail",
		SourceMovieID: &sourceMovieID,
		Status:        "failed",
	}
	if !isRetryableSupplementJob(job) {
		t.Fatal("expected failed avbase movie_detail job to be retryable")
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
