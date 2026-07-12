package main

import (
	"context"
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

func TestNormalizeSupplementMovieDetailBatchIDsTrimsAndDeduplicates(t *testing.T) {
	got, err := normalizeSupplementMovieDetailBatchIDs([]string{" JUR-418 ", "", "JUR-418", "NAAC-47"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "JUR-418" || got[1] != "NAAC-47" {
		t.Fatalf("normalized ids = %#v, want [JUR-418 NAAC-47]", got)
	}
}

func TestNormalizeSupplementMovieDetailBatchIDsEnforcesMaximum(t *testing.T) {
	if _, err := normalizeSupplementMovieDetailBatchIDs([]string{"A", "B", "C"}, 2); err == nil {
		t.Fatal("expected excessive explicit id batch to fail")
	}
}

func TestCreateSupplementMovieDetailBatchJobsRejectsMalformedJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/detail/jobs/batch", createSupplementMovieDetailBatchJobs)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/detail/jobs/batch?source=all", strings.NewReader("{bad-json"))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
	}
}

func TestCreateSupplementMovieDetailBatchJobsRejectsExplicitEmptyIDs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/detail/jobs/batch", createSupplementMovieDetailBatchJobs)

	for _, body := range []string{`{}`, `{"source_movie_ids":[]}`, `{"source_movie_ids":[" "]}`} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/detail/jobs/batch?source=all", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("body %s status = %d response = %s, want 400", body, w.Code, w.Body.String())
		}
	}
}

func TestRequeueStaleActiveSupplementJobsPreservesFreshWork(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		repo := newSupplementRepository(pool)
		if err := repo.EnsureSupplementRuntimeSchema(ctx); err != nil {
			t.Fatal(err)
		}
		var staleID, freshID int64
		if err := pool.QueryRow(ctx, `
			INSERT INTO source_fetch_jobs (
				source, job_type, source_movie_id, status, started_at, created_at, next_run_at
			) VALUES ('avbase', 'movie_detail', 'STALE-REQUEUE-TEST', 'running', NOW() - INTERVAL '40 minutes', NOW() - INTERVAL '40 minutes', NOW())
			RETURNING id
		`).Scan(&staleID); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `
			INSERT INTO source_fetch_jobs (
				source, job_type, source_movie_id, status, started_at, created_at, next_run_at
			) VALUES ('avbase', 'movie_detail', 'FRESH-REQUEUE-TEST', 'running', NOW() - INTERVAL '5 minutes', NOW() - INTERVAL '5 minutes', NOW())
			RETURNING id
		`).Scan(&freshID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), "DELETE FROM source_fetch_jobs WHERE id = ANY($1)", []int64{staleID, freshID})
		})

		requeued, err := repo.RequeueStaleActiveSupplementJobs(ctx, 35*time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if requeued < 1 {
			t.Fatalf("requeued = %d, want at least 1", requeued)
		}

		var staleStatus, freshStatus string
		var staleStartedAt *time.Time
		if err := pool.QueryRow(ctx, "SELECT status, started_at FROM source_fetch_jobs WHERE id = $1", staleID).Scan(&staleStatus, &staleStartedAt); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, "SELECT status FROM source_fetch_jobs WHERE id = $1", freshID).Scan(&freshStatus); err != nil {
			t.Fatal(err)
		}
		if staleStatus != "queued" || staleStartedAt != nil {
			t.Fatalf("stale job status/start = %s/%v, want queued/nil", staleStatus, staleStartedAt)
		}
		if freshStatus != "running" {
			t.Fatalf("fresh job status = %s, want running", freshStatus)
		}
	})
}

func TestCreateSupplementMovieDetailJobBackfillsActressOnExistingJob(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		repo := newSupplementRepository(pool)
		if err := repo.EnsureSupplementRuntimeSchema(ctx); err != nil {
			t.Fatal(err)
		}
		first, existing, err := repo.CreateSupplementMovieDetailJob(ctx, "avbase", "ACTRESS-BACKFILL-TEST", 0)
		if err != nil {
			t.Fatal(err)
		}
		if existing {
			t.Fatal("first job unexpectedly existed")
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), "DELETE FROM source_fetch_jobs WHERE id = $1", first.ID)
		})

		second, existing, err := repo.CreateSupplementMovieDetailJob(ctx, "avbase", "ACTRESS-BACKFILL-TEST", 1020504)
		if err != nil {
			t.Fatal(err)
		}
		if !existing || second.ID != first.ID {
			t.Fatalf("second job = %#v existing=%v, want reused id %d", second, existing, first.ID)
		}
		if second.LocalActressID == nil || *second.LocalActressID != 1020504 {
			t.Fatalf("local_actress_id = %v, want 1020504", second.LocalActressID)
		}
	})
}

func TestCreateGfriendsAvatarSyncJobQueuesAndReusesActiveJob(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		if err := newSupplementRepository(pool).EnsureSupplementRuntimeSchema(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
			DELETE FROM source_fetch_jobs
			WHERE source = 'gfriends' AND job_type = 'actress_avatar_sync'
		`); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `
				DELETE FROM source_fetch_jobs
				WHERE source = 'gfriends' AND job_type = 'actress_avatar_sync'
			`)
		})

		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.POST("/avatars/gfriends/jobs", createGfriendsAvatarSyncJob)

		first := httptest.NewRecorder()
		r.ServeHTTP(first, httptest.NewRequest(http.MethodPost, "/avatars/gfriends/jobs", nil))
		if first.Code != http.StatusAccepted {
			t.Fatalf("first status = %d body = %s, want 202", first.Code, first.Body.String())
		}
		var firstResult SupplementJobStartResult
		if err := json.Unmarshal(first.Body.Bytes(), &firstResult); err != nil {
			t.Fatal(err)
		}
		if firstResult.Existing || firstResult.Status != "queued" || firstResult.JobID == 0 {
			t.Fatalf("first result = %+v, want new queued job", firstResult)
		}

		second := httptest.NewRecorder()
		r.ServeHTTP(second, httptest.NewRequest(http.MethodPost, "/avatars/gfriends/jobs", nil))
		if second.Code != http.StatusAccepted {
			t.Fatalf("second status = %d body = %s, want 202", second.Code, second.Body.String())
		}
		var secondResult SupplementJobStartResult
		if err := json.Unmarshal(second.Body.Bytes(), &secondResult); err != nil {
			t.Fatal(err)
		}
		if !secondResult.Existing || secondResult.JobID != firstResult.JobID {
			t.Fatalf("second result = %+v, want existing job id %d", secondResult, firstResult.JobID)
		}

		job, err := newSupplementRepository(pool).GetSupplementJob(ctx, firstResult.JobID)
		if err != nil {
			t.Fatal(err)
		}
		if job.Source != gfriendsSourceName || job.JobType != gfriendsAvatarSyncJobType {
			t.Fatalf("job = %+v, want gfriends avatar sync", job)
		}
		if job.SourceMovieID == nil || *job.SourceMovieID != gfriendsAvatarSyncJobKey {
			t.Fatalf("source_movie_id = %v, want %q", job.SourceMovieID, gfriendsAvatarSyncJobKey)
		}
	})
}

func TestRunClaimedSupplementJobDispatchesGfriendsAvatarSync(t *testing.T) {
	original := runGfriendsAvatarSyncJob
	t.Cleanup(func() {
		runGfriendsAvatarSyncJob = original
	})

	called := false
	runGfriendsAvatarSyncJob = func(ctx context.Context, jobID int64) {
		called = true
		if jobID != 42 {
			t.Fatalf("jobID = %d, want 42", jobID)
		}
	}

	runClaimedSupplementJob(context.Background(), SupplementJob{
		ID:      42,
		Source:  gfriendsSourceName,
		JobType: gfriendsAvatarSyncJobType,
	})

	if !called {
		t.Fatal("runGfriendsAvatarSyncJob was not called")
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

func TestListSupplementJobsFiltersByErrorProvider(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		source := "codex-provider-filter"
		if err := newSupplementRepository(pool).EnsureSupplementRuntimeSchema(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
			DELETE FROM source_fetch_jobs
			WHERE source = $1;
		`, source); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO source_fetch_jobs (source, job_type, source_movie_id, status, last_error, created_at)
			VALUES
				($1, 'movie_detail', 'codex-avbase-match', 'failed', 'partial retryable detail failures: avbase: avbase request failed: 404 Not Found; fanza: no high-confidence fanza candidate', NOW()),
				($1, 'movie_detail', 'codex-fanza-match', 'failed', 'partial retryable detail failures: fanza: no high-confidence fanza candidate', NOW() - INTERVAL '1 minute'),
				($1, 'movie_detail', 'codex-mention-only', 'failed', 'partial retryable detail failures: fanza: avbase was mentioned inside another provider error', NOW() - INTERVAL '2 minutes'),
				($1, 'movie_detail', 'codex-no-error', 'failed', NULL, NOW() - INTERVAL '3 minutes');
		`, source); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `
				DELETE FROM source_fetch_jobs
				WHERE source = $1;
			`, source)
		})

		jobs, totalCount, err := newSupplementRepository(pool).ListSupplementJobs(ctx, SupplementJobQuery{
			Page:          1,
			PageSize:      10,
			Source:        source,
			Status:        "failed",
			ErrorProvider: avbaseSourceName,
		})
		if err != nil {
			t.Fatal(err)
		}

		if totalCount != 1 || len(jobs) != 1 {
			t.Fatalf("filtered jobs total=%d len=%d, want one avbase failure", totalCount, len(jobs))
		}
		if jobs[0].SourceMovieID == nil || *jobs[0].SourceMovieID != "codex-avbase-match" {
			t.Fatalf("filtered job source_movie_id = %v, want codex-avbase-match", jobs[0].SourceMovieID)
		}
	})
}

func TestListSupplementJobsFiltersByErrorReason(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		source := "codex-reason-filter"
		if err := newSupplementRepository(pool).EnsureSupplementRuntimeSchema(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
			DELETE FROM source_fetch_jobs
			WHERE source = $1;
		`, source); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO source_fetch_jobs (source, job_type, source_movie_id, status, last_error, created_at)
			VALUES
				($1, 'movie_detail', 'codex-concurrency', 'failed', 'supplement job concurrency limit reached', NOW()),
				($1, 'movie_detail', 'codex-write', 'failed', 'ERROR: null value in column "sample_image_urls" of relation "source_movie_details" violates not-null constraint (SQLSTATE 23502)', NOW() - INTERVAL '1 minute'),
				($1, 'movie_detail', 'codex-request', 'failed', 'avbase: avbase request failed: 404 Not Found', NOW() - INTERVAL '2 minutes');
		`, source); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `
				DELETE FROM source_fetch_jobs
				WHERE source = $1;
			`, source)
		})

		jobs, totalCount, err := newSupplementRepository(pool).ListSupplementJobs(ctx, SupplementJobQuery{
			Page:        1,
			PageSize:    10,
			Source:      source,
			Status:      "failed",
			ErrorReason: "concurrency_limit",
		})
		if err != nil {
			t.Fatal(err)
		}

		if totalCount != 1 || len(jobs) != 1 {
			t.Fatalf("filtered jobs total=%d len=%d, want one concurrency failure", totalCount, len(jobs))
		}
		if jobs[0].SourceMovieID == nil || *jobs[0].SourceMovieID != "codex-concurrency" {
			t.Fatalf("filtered job source_movie_id = %v, want codex-concurrency", jobs[0].SourceMovieID)
		}
	})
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
