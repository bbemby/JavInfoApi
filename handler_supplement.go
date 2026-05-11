package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

const supplementJobWorkerCount = 2

var supplementJobWake = make(chan struct{}, 1)

func bindOptionalSupplementJSON(c *gin.Context, target any) bool {
	if c.Request.Body == nil {
		return true
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON body"})
		return false
	}
	if strings.TrimSpace(string(body)) == "" {
		return true
	}
	if err := json.Unmarshal(body, target); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON body"})
		return false
	}
	return true
}

func supplementAdminMiddleware(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if token == "" {
			c.Next()
			return
		}

		auth := c.GetHeader("Authorization")
		provided := ""
		if strings.HasPrefix(auth, "Bearer ") {
			provided = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
		if provided == "" {
			provided = c.GetHeader("X-Supplement-Admin-Token")
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "supplement admin token required"})
			return
		}
		c.Next()
	}
}

func isRetryableSupplementJob(job SupplementJob) bool {
	if job.Status != "failed" {
		return false
	}
	if job.JobType == "actress_filmography" {
		return job.Source == avbaseSourceName && job.LocalActressID != nil
	}
	if job.JobType == "movie_detail" {
		return supportsDetailJobSource(job.Source) && job.SourceMovieID != nil && strings.TrimSpace(*job.SourceMovieID) != ""
	}
	return false
}

func shouldStartSupplementJob(job SupplementJob, existing bool) bool {
	return !existing && job.Status == "queued"
}

func notifySupplementJobWorkers() {
	select {
	case supplementJobWake <- struct{}{}:
	default:
	}
}

func startSupplementJobWorkers(ctx context.Context, repo *supplementRepository, workerCount int) {
	if workerCount < 1 {
		workerCount = 1
	}
	for i := 0; i < workerCount; i++ {
		go supplementJobWorker(ctx, repo)
	}
	notifySupplementJobWorkers()
}

func supplementJobWorker(ctx context.Context, repo *supplementRepository) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		job, err := repo.ClaimNextSupplementJob(ctx)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				nextRunAt, _ := repo.NextQueuedSupplementJobRunAt(ctx)
				if !waitForSupplementJobWake(ctx, supplementJobIdleDelay(time.Now(), nextRunAt)) {
					return
				}
				continue
			}
			if !waitForSupplementJobWake(ctx, 2*time.Second) {
				return
			}
			continue
		}
		if next := supplementSourceHealth.NextAvailableAt(job.Source); next != nil && !isAllSource(job.Source) {
			_ = repo.DeferSupplementJob(ctx, job.ID, *next, "source is paused or cooling down")
			continue
		}
		runClaimedSupplementJob(job)
	}
}

func supplementJobIdleDelay(now time.Time, nextRunAt *time.Time) time.Duration {
	const fallback = 5 * time.Second
	if nextRunAt == nil {
		return fallback
	}
	delay := nextRunAt.Sub(now)
	if delay < 0 {
		return 0
	}
	return delay
}

func waitForSupplementJobWake(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		return true
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-supplementJobWake:
		return true
	case <-timer.C:
		return true
	}
}

func runClaimedSupplementJob(job SupplementJob) {
	switch job.JobType {
	case "actress_filmography":
		if job.LocalActressID == nil {
			_ = newSupplementRepository(pool).MarkSupplementJobFailed(context.Background(), job.ID, errors.New("actress_filmography job has no local_actress_id"))
			return
		}
		runSupplementFilmographyJob(job.ID, *job.LocalActressID, job.Source)
	case "movie_detail":
		if job.SourceMovieID == nil || strings.TrimSpace(*job.SourceMovieID) == "" {
			_ = newSupplementRepository(pool).MarkSupplementJobFailed(context.Background(), job.ID, errors.New("movie_detail job has no source_movie_id"))
			return
		}
		runSupplementMovieDetailJob(job.ID, job.Source, *job.SourceMovieID)
	default:
		_ = newSupplementRepository(pool).MarkSupplementJobFailed(context.Background(), job.ID, errors.New("unsupported supplement job type: "+job.JobType))
	}
}

func supplementActressFilmography(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}

	source := c.DefaultQuery("source", avbaseSourceName)
	if source != avbaseSourceName {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported supplement source: " + source})
		return
	}
	if supplementSourceHealth.IsCoolingDown(source) {
		writeSupplementError(c, coolingDownSourceError(source))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()

	service := NewFilmographyService(NewAVBaseClient(), newSupplementRepository(pool))
	result, err := service.SupplementActressFilmography(ctx, id)
	if err != nil {
		supplementSourceHealth.RecordFailure(source, err)
		writeSupplementError(c, err)
		return
	}
	supplementSourceHealth.RecordSuccess(source)

	c.JSON(http.StatusOK, result)
}

func supplementMovieDetail(c *gin.Context) {
	source := normalizeSourceName(c.DefaultQuery("source", avbaseSourceName))
	if !supportsDetailJobSource(source) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported detail source: " + source})
		return
	}
	sourceMovieID := strings.TrimSpace(c.Query("source_movie_id"))
	if sourceMovieID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "source_movie_id is required"})
		return
	}
	if !isAllSource(source) && supplementSourceHealth.IsCoolingDown(source) {
		writeSupplementError(c, coolingDownSourceError(source))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()

	var service interface {
		EnrichMovie(context.Context, string) (*MovieDetailResult, error)
	}
	if isAllSource(source) {
		service = NewDefaultMovieDetailAllService(newSupplementRepository(pool))
	} else {
		provider, _ := newDetailProvider(source)
		service = NewMovieDetailService(provider, newSupplementRepository(pool))
	}
	result, err := service.EnrichMovie(ctx, sourceMovieID)
	if err != nil {
		if !isAllSource(source) && shouldRecordSupplementSourceFailure(err) {
			supplementSourceHealth.RecordFailure(source, err)
		}
		writeSupplementError(c, err)
		return
	}
	if !isAllSource(source) {
		supplementSourceHealth.RecordSuccess(source)
	}
	c.JSON(http.StatusOK, result)
}

func createSupplementFilmographyJob(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}

	source := c.DefaultQuery("source", avbaseSourceName)
	if source != avbaseSourceName {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported supplement source: " + source})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	repo := newSupplementRepository(pool)
	job, existing, err := repo.CreateSupplementJob(ctx, source, "actress_filmography", id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if shouldStartSupplementJob(job, existing) {
		notifySupplementJobWorkers()
	}

	c.JSON(http.StatusAccepted, SupplementJobStartResult{JobID: job.ID, Status: job.Status, Existing: existing})
}

func createSupplementMovieDetailJob(c *gin.Context) {
	source := normalizeSourceName(c.DefaultQuery("source", avbaseSourceName))
	if !supportsDetailJobSource(source) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported detail source: " + source})
		return
	}
	sourceMovieID := strings.TrimSpace(c.Query("source_movie_id"))
	if sourceMovieID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "source_movie_id is required"})
		return
	}
	localActressID := getQueryInt(c, "actress_id", 0)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	repo := newSupplementRepository(pool)
	job, existing, err := repo.CreateSupplementMovieDetailJob(ctx, source, sourceMovieID, localActressID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if shouldStartSupplementJob(job, existing) {
		notifySupplementJobWorkers()
	}
	c.JSON(http.StatusAccepted, SupplementJobStartResult{JobID: job.ID, Status: job.Status, Existing: existing})
}

func createSupplementMovieDetailBatchJobs(c *gin.Context) {
	source := normalizeSourceName(c.DefaultQuery("source", avbaseSourceName))
	if !supportsDetailJobSource(source) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported detail source: " + source})
		return
	}
	limit := getQueryInt(c, "limit", 20)
	if limit < 1 || limit > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "limit must be between 1 and 100"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	repo := newSupplementRepository(pool)
	listSource := source
	if isAllSource(source) {
		listSource = ""
	}
	movies, _, err := repo.ListSupplementMovies(ctx, SupplementMovieQuery{
		Page:              1,
		PageSize:          limit,
		Source:            listSource,
		Matched:           parseOptionalBoolQuery(c, "matched"),
		LocalActressID:    getQueryInt(c, "actress_id", 0),
		Q:                 c.Query("q"),
		MissingCover:      parseOptionalBoolQuery(c, "missing_cover"),
		MissingRuntime:    parseOptionalBoolQuery(c, "missing_runtime"),
		MissingMaker:      parseOptionalBoolQuery(c, "missing_maker"),
		MissingCategories: parseOptionalBoolQuery(c, "missing_categories"),
		MaxCompleteness:   getQueryInt(c, "max_completeness", -1),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	result := SupplementMovieDetailBatchJobResult{JobIDs: []int64{}}
	for _, movie := range movies {
		sourceMovieID := movieDetailSeedID(movie)
		if sourceMovieID == "" {
			result.Skipped++
			continue
		}
		localActressID := 0
		if movie.LocalActressID != nil {
			localActressID = *movie.LocalActressID
		}
		job, existing, err := repo.CreateSupplementMovieDetailJob(ctx, source, sourceMovieID, localActressID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		result.JobIDs = append(result.JobIDs, job.ID)
		if existing {
			result.Existing++
			continue
		}
		result.Queued++
		if shouldStartSupplementJob(job, existing) {
			notifySupplementJobWorkers()
		}
	}
	c.JSON(http.StatusAccepted, result)
}

func movieDetailSeedID(movie SupplementMovieSummary) string {
	if movie.SourceMovieID != nil && strings.TrimSpace(*movie.SourceMovieID) != "" {
		return strings.TrimSpace(*movie.SourceMovieID)
	}
	if movie.CanonicalNumber != nil && strings.TrimSpace(*movie.CanonicalNumber) != "" {
		return strings.TrimSpace(*movie.CanonicalNumber)
	}
	if movie.DvdID != nil && strings.TrimSpace(*movie.DvdID) != "" {
		return strings.TrimSpace(*movie.DvdID)
	}
	return ""
}

func runSupplementFilmographyJob(jobID int64, actressID int, source string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	repo := newSupplementRepository(pool)
	if supplementSourceHealth.IsCoolingDown(source) {
		err := coolingDownSourceError(source)
		_ = repo.MarkSupplementJobFailed(ctx, jobID, err)
		return
	}

	provider, ok := newFilmographyProvider(source)
	if !ok {
		_ = repo.MarkSupplementJobFailed(ctx, jobID, errors.New("unsupported supplement source: "+source))
		return
	}

	service := NewFilmographyService(provider, repo)
	result, err := service.SupplementActressFilmography(ctx, actressID)
	if err != nil {
		supplementSourceHealth.RecordFailure(source, err)
		_ = repo.MarkSupplementJobFailed(ctx, jobID, err)
		return
	}
	supplementSourceHealth.RecordSuccess(source)
	_ = repo.MarkSupplementJobSucceeded(ctx, jobID, result)
}

func runSupplementMovieDetailJob(jobID int64, source, sourceMovieID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	repo := newSupplementRepository(pool)
	if !supportsDetailJobSource(source) {
		_ = repo.MarkSupplementJobFailed(ctx, jobID, errors.New("unsupported detail source: "+source))
		return
	}
	if !isAllSource(source) && supplementSourceHealth.IsCoolingDown(source) {
		err := coolingDownSourceError(source)
		_ = repo.MarkSupplementJobFailed(ctx, jobID, err)
		return
	}
	var service interface {
		EnrichMovie(context.Context, string) (*MovieDetailResult, error)
	}
	if isAllSource(source) {
		service = NewDefaultMovieDetailAllService(repo)
	} else {
		provider, _ := newDetailProvider(source)
		service = NewMovieDetailService(provider, repo)
	}
	result, err := service.EnrichMovie(ctx, sourceMovieID)
	if err != nil {
		if !isAllSource(source) && shouldRecordSupplementSourceFailure(err) {
			supplementSourceHealth.RecordFailure(source, err)
		}
		_ = repo.MarkSupplementJobFailed(ctx, jobID, err)
		return
	}
	if !isAllSource(source) {
		supplementSourceHealth.RecordSuccess(source)
	}
	_ = repo.MarkSupplementMovieDetailJobSucceeded(ctx, jobID, result)
}

func listSupplementJobs(c *gin.Context) {
	page := getQueryInt(c, "page", 1)
	pageSize := getQueryInt(c, "page_size", 20)
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	repo := newSupplementRepository(pool)
	jobs, totalCount, err := repo.ListSupplementJobs(ctx, SupplementJobQuery{
		Page:           page,
		PageSize:       pageSize,
		Source:         c.Query("source"),
		Status:         c.Query("status"),
		LocalActressID: getQueryInt(c, "actress_id", 0),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, PaginatedResponse{
		Data:       jobs,
		Page:       page,
		PageSize:   pageSize,
		TotalCount: totalCount,
		TotalPages: (totalCount + pageSize - 1) / pageSize,
	})
}

func getSupplementJob(c *gin.Context) {
	id, ok := parsePositiveInt64Param(c, "id")
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	job, err := newSupplementRepository(pool).GetSupplementJob(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "supplement job not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, job)
}

func retrySupplementJob(c *gin.Context) {
	id, ok := parsePositiveInt64Param(c, "id")
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	repo := newSupplementRepository(pool)
	job, err := repo.GetSupplementJob(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "supplement job not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !isRetryableSupplementJob(job) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "job is retryable only when it is a failed avbase actress_filmography job or failed supported movie_detail job"})
		return
	}

	var newJob SupplementJob
	var existing bool
	if job.JobType == "movie_detail" && job.SourceMovieID != nil {
		localActressID := 0
		if job.LocalActressID != nil {
			localActressID = *job.LocalActressID
		}
		newJob, existing, err = repo.CreateSupplementMovieDetailJob(ctx, job.Source, *job.SourceMovieID, localActressID)
	} else {
		newJob, existing, err = repo.CreateSupplementJob(ctx, job.Source, job.JobType, *job.LocalActressID)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if shouldStartSupplementJob(newJob, existing) {
		notifySupplementJobWorkers()
	}

	c.JSON(http.StatusAccepted, SupplementJobStartResult{JobID: newJob.ID, Status: newJob.Status, Existing: existing})
}

func cancelSupplementJob(c *gin.Context) {
	id, ok := parsePositiveInt64Param(c, "id")
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	err := newSupplementRepository(pool).MarkSupplementJobCanceled(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "job is not active or does not exist"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, SupplementJobActionResult{JobID: id, Status: "failed"})
}

func recoverStaleSupplementJobs(c *gin.Context) {
	olderThanMinutes := getQueryInt(c, "older_than_minutes", 30)
	if olderThanMinutes < 1 {
		olderThanMinutes = 30
	}
	if olderThanMinutes > 1440 {
		olderThanMinutes = 1440
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	recovered, err := newSupplementRepository(pool).MarkStaleActiveSupplementJobsFailed(ctx, time.Duration(olderThanMinutes)*time.Minute)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"recovered": recovered, "older_than_minutes": olderThanMinutes})
}

func getSupplementActressStatus(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}
	source := c.DefaultQuery("source", avbaseSourceName)
	if source != avbaseSourceName {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported supplement source: " + source})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	status, err := newSupplementRepository(pool).GetSupplementActressStatus(ctx, id, source)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, status)
}

func refreshSupplementActressResolved(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	refreshed, err := newSupplementRepository(pool).RefreshResolvedActress(ctx, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"actress_id": id, "resolved_refreshed": refreshed})
}

func listSupplementMovies(c *gin.Context) {
	page := getQueryInt(c, "page", 1)
	pageSize := getQueryInt(c, "page_size", 20)
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	var matched *bool
	if rawMatched := c.Query("matched"); rawMatched != "" {
		parsed, err := strconv.ParseBool(rawMatched)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "matched must be true or false"})
			return
		}
		matched = &parsed
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	movies, totalCount, err := newSupplementRepository(pool).ListSupplementMovies(ctx, SupplementMovieQuery{
		Page:              page,
		PageSize:          pageSize,
		Matched:           matched,
		Source:            c.Query("source"),
		LocalActressID:    getQueryInt(c, "actress_id", 0),
		Q:                 c.Query("q"),
		MissingCover:      parseOptionalBoolQuery(c, "missing_cover"),
		MissingRuntime:    parseOptionalBoolQuery(c, "missing_runtime"),
		MissingMaker:      parseOptionalBoolQuery(c, "missing_maker"),
		MissingCategories: parseOptionalBoolQuery(c, "missing_categories"),
		MaxCompleteness:   getQueryInt(c, "max_completeness", -1),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, PaginatedResponse{
		Data:       movies,
		Page:       page,
		PageSize:   pageSize,
		TotalCount: totalCount,
		TotalPages: (totalCount + pageSize - 1) / pageSize,
	})
}

func getSupplementMovieSources(c *gin.Context) {
	id, ok := parsePositiveInt64Param(c, "id")
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	result, err := newSupplementRepository(pool).GetSupplementMovieSources(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "supplement movie not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

func manualMatchSupplementMovie(c *gin.Context) {
	id, ok := parsePositiveInt64Param(c, "id")
	if !ok {
		return
	}
	var req SupplementMovieManualActionRequest
	if !bindOptionalSupplementJSON(c, &req) {
		return
	}
	if req.ContentID == "" {
		req.ContentID = c.Query("content_id")
	}
	if strings.TrimSpace(req.ContentID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "content_id is required"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	repo := newSupplementRepository(pool)
	if err := repo.ManualMatchSupplementMovie(ctx, id, req.ContentID, req.Reason); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "supplement movie or content_id not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	refreshed, err := refreshSupplementMovieActors(ctx, repo, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, SupplementMovieManualActionResult{
		SupplementMovieID: id,
		Status:            MatchStatusMatchedR18,
		MatchedContentID:  strings.TrimSpace(strings.ToLower(req.ContentID)),
		ResolvedRefreshed: refreshed,
	})
}

func ignoreSupplementMovie(c *gin.Context) {
	id, ok := parsePositiveInt64Param(c, "id")
	if !ok {
		return
	}
	var req SupplementMovieManualActionRequest
	if !bindOptionalSupplementJSON(c, &req) {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	repo := newSupplementRepository(pool)
	if err := repo.IgnoreSupplementMovie(ctx, id, req.Reason); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "supplement movie not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	refreshed, err := refreshSupplementMovieActors(ctx, repo, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, SupplementMovieManualActionResult{SupplementMovieID: id, Status: MatchStatusManualIgnored, ResolvedRefreshed: refreshed})
}

func unmatchSupplementMovie(c *gin.Context) {
	id, ok := parsePositiveInt64Param(c, "id")
	if !ok {
		return
	}
	var req SupplementMovieManualActionRequest
	if !bindOptionalSupplementJSON(c, &req) {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	repo := newSupplementRepository(pool)
	if err := repo.UnmatchSupplementMovie(ctx, id, req.Reason); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "supplement movie not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	refreshed, err := refreshSupplementMovieActors(ctx, repo, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, SupplementMovieManualActionResult{SupplementMovieID: id, Status: MatchStatusCandidate, ResolvedRefreshed: refreshed})
}

func refreshSupplementMovieActors(ctx context.Context, repo *supplementRepository, supplementID int64) (int, error) {
	actressIDs, err := repo.SupplementMovieActressIDs(ctx, supplementID)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, actressID := range actressIDs {
		refreshed, err := repo.RefreshResolvedActress(ctx, actressID)
		if err != nil {
			return total, err
		}
		total += refreshed
	}
	if len(actressIDs) == 0 {
		return repo.RefreshResolvedMovie(ctx, supplementID)
	}
	return total, nil
}

func getSupplementStats(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	stats, err := newSupplementRepository(pool).GetSupplementStats(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, stats)
}

func listSupplementSources(c *gin.Context) {
	c.JSON(http.StatusOK, supplementSourceCapabilities())
}

func listSupplementSourceHealth(c *gin.Context) {
	c.JSON(http.StatusOK, supplementSourceHealth.Statuses(DefaultSourceRegistry()))
}

func listSupplementSourceBudgets(c *gin.Context) {
	c.JSON(http.StatusOK, supplementSourceBudget.Statuses(DefaultSourceRegistry()))
}

func listSupplementProviderSmokeRuns(c *gin.Context) {
	limit := clampProviderSmokeRunListLimit(getQueryInt(c, "limit", 10))
	source := normalizeSourceName(c.Query("source"))
	if source != "" && (!supportsDetailJobSource(source) || isAllSource(source)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported detail source: " + source})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	runs, err := newSupplementRepository(pool).ListProviderSmokeRuns(ctx, limit, source)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, runs)
}

func runSupplementProviderSmoke(c *gin.Context) {
	var req ProviderSmokeRequest
	if !bindOptionalSupplementJSON(c, &req) {
		return
	}

	samples, err := providerSmokeSamplesFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	timeout := providerSmokeTimeout(req.TimeoutSeconds)

	ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
	defer cancel()

	reports := runProviderSmoke(ctx, samples)
	response := ProviderSmokeResponse{
		GeneratedAt: time.Now().UTC(),
		Total:       len(reports),
		Reports:     reports,
	}
	for _, report := range reports {
		if report.OK {
			response.OK++
		} else {
			response.Failed++
		}
	}
	if pool != nil {
		persistCtx, persistCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer persistCancel()
		repo := newSupplementRepository(pool)
		if _, err := repo.InsertProviderSmokeRun(persistCtx, req, response); err != nil {
			log.Printf("Failed to persist provider smoke run: %v", err)
		} else if pruned, err := repo.PruneProviderSmokeRuns(persistCtx, providerSmokeRunRetentionLimit); err != nil {
			log.Printf("Failed to prune provider smoke runs: %v", err)
		} else if pruned > 0 {
			log.Printf("Pruned %d provider smoke run(s)", pruned)
		}
	}
	c.JSON(http.StatusOK, response)
}

func providerSmokeTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = 90
	}
	if seconds < 5 {
		seconds = 5
	}
	if seconds > 180 {
		seconds = 180
	}
	return time.Duration(seconds) * time.Second
}

func providerSmokeSamplesFromRequest(req ProviderSmokeRequest) ([]ProviderSmokeSample, error) {
	if len(req.Samples) > 0 {
		if len(req.Samples) > 20 {
			return nil, errors.New("samples cannot exceed 20")
		}
		return normalizeProviderSmokeSamples(req.Samples)
	}
	source := normalizeSourceName(req.Source)
	sourceMovieID := strings.TrimSpace(req.SourceMovieID)
	if sourceMovieID != "" {
		return normalizeProviderSmokeSamples([]ProviderSmokeSample{{
			Name:          req.Name,
			Source:        source,
			SourceMovieID: sourceMovieID,
		}})
	}
	samples := defaultProviderSmokeSamples()
	if source == "" {
		return samples, nil
	}
	filtered := make([]ProviderSmokeSample, 0, len(samples))
	for _, sample := range samples {
		if normalizeSourceName(sample.Source) == source {
			filtered = append(filtered, sample)
		}
	}
	if len(filtered) == 0 {
		return nil, errors.New("no default smoke samples for source: " + source)
	}
	return filtered, nil
}

func normalizeProviderSmokeSamples(samples []ProviderSmokeSample) ([]ProviderSmokeSample, error) {
	normalized := make([]ProviderSmokeSample, 0, len(samples))
	for _, sample := range samples {
		sample.Source = normalizeSourceName(sample.Source)
		sample.SourceMovieID = strings.TrimSpace(sample.SourceMovieID)
		sample.Name = strings.TrimSpace(sample.Name)
		if sample.Source == "" {
			return nil, errors.New("sample source is required")
		}
		if sample.SourceMovieID == "" {
			return nil, errors.New("sample source_movie_id is required")
		}
		if !supportsDetailJobSource(sample.Source) || isAllSource(sample.Source) {
			return nil, errors.New("unsupported detail source: " + sample.Source)
		}
		if sample.Name == "" {
			sample.Name = sample.Source + " " + sample.SourceMovieID
		}
		normalized = append(normalized, sample)
	}
	if len(normalized) == 0 {
		return nil, errors.New("at least one smoke sample is required")
	}
	return normalized, nil
}

func pauseSupplementSource(c *gin.Context) {
	source := normalizeSourceName(c.Param("source"))
	var req SupplementSourcePauseRequest
	if !bindOptionalSupplementJSON(c, &req) {
		return
	}
	durationMinutes := req.DurationMinutes
	if durationMinutes <= 0 {
		durationMinutes = 24 * 60
	}
	if durationMinutes < 5 {
		durationMinutes = 5
	}
	if durationMinutes > 7*24*60 {
		durationMinutes = 7 * 24 * 60
	}
	status, err := supplementSourceHealth.Pause(source, req.Reason, time.Duration(durationMinutes)*time.Minute, DefaultSourceRegistry())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, SupplementSourceActionResult{Source: source, Status: status.RuntimeStatus, Health: status})
}

func resumeSupplementSource(c *gin.Context) {
	source := normalizeSourceName(c.Param("source"))
	status, err := supplementSourceHealth.Resume(source, DefaultSourceRegistry())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, SupplementSourceActionResult{Source: source, Status: status.RuntimeStatus, Health: status})
}

func parsePositiveIDParam(c *gin.Context, name string) (int, bool) {
	id, err := strconv.Atoi(c.Param(name))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": name + " must be a positive integer"})
		return 0, false
	}
	return id, true
}

func parsePositiveInt64Param(c *gin.Context, name string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": name + " must be a positive integer"})
		return 0, false
	}
	return id, true
}

func writeSupplementError(c *gin.Context, err error) {
	var httpErr *supplementHTTPError
	switch {
	case errors.As(err, &httpErr):
		c.JSON(httpErr.status, gin.H{"error": httpErr.msg})
	case errors.Is(err, pgx.ErrNoRows):
		c.JSON(http.StatusNotFound, gin.H{"error": "actress not found"})
	case errors.Is(err, ErrActressNameMissing):
		c.JSON(http.StatusBadRequest, gin.H{"error": "actress has no usable name"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}
