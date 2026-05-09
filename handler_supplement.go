package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

var supplementJobTokens = make(chan struct{}, 2)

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
	if job.Source != avbaseSourceName || job.Status != "failed" {
		return false
	}
	if job.JobType == "actress_filmography" {
		return job.LocalActressID != nil
	}
	if job.JobType == "movie_detail" {
		return job.SourceMovieID != nil && strings.TrimSpace(*job.SourceMovieID) != ""
	}
	return false
}

func shouldStartSupplementJob(job SupplementJob, existing bool) bool {
	return !existing && job.Status == "queued"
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

	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()

	service := NewFilmographyService(NewAVBaseClient(), newSupplementRepository(pool))
	result, err := service.SupplementActressFilmography(ctx, id)
	if err != nil {
		writeSupplementError(c, err)
		return
	}

	c.JSON(http.StatusOK, result)
}

func supplementMovieDetail(c *gin.Context) {
	source := c.DefaultQuery("source", avbaseSourceName)
	provider, ok := newDetailProvider(source)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported detail source: " + source})
		return
	}
	sourceMovieID := strings.TrimSpace(c.Query("source_movie_id"))
	if sourceMovieID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "source_movie_id is required"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()

	service := NewMovieDetailService(provider, newSupplementRepository(pool))
	result, err := service.EnrichMovie(ctx, sourceMovieID)
	if err != nil {
		writeSupplementError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func newDetailProvider(source string) (DetailProvider, bool) {
	switch source {
	case avbaseSourceName:
		return NewAVBaseClient(), true
	default:
		return nil, false
	}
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
		go runSupplementFilmographyJob(job.ID, id, source)
	}

	c.JSON(http.StatusAccepted, SupplementJobStartResult{JobID: job.ID, Status: job.Status, Existing: existing})
}

func createSupplementMovieDetailJob(c *gin.Context) {
	source := c.DefaultQuery("source", avbaseSourceName)
	if _, ok := newDetailProvider(source); !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported detail source: " + source})
		return
	}
	sourceMovieID := strings.TrimSpace(c.Query("source_movie_id"))
	if sourceMovieID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "source_movie_id is required"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	repo := newSupplementRepository(pool)
	job, existing, err := repo.CreateSupplementMovieDetailJob(ctx, source, sourceMovieID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if shouldStartSupplementJob(job, existing) {
		go runSupplementMovieDetailJob(job.ID, source, sourceMovieID)
	}
	c.JSON(http.StatusAccepted, SupplementJobStartResult{JobID: job.ID, Status: job.Status, Existing: existing})
}

func createSupplementMovieDetailBatchJobs(c *gin.Context) {
	source := c.DefaultQuery("source", avbaseSourceName)
	if _, ok := newDetailProvider(source); !ok {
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
	movies, _, err := repo.ListSupplementMovies(ctx, SupplementMovieQuery{
		Page:              1,
		PageSize:          limit,
		Source:            source,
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
		if movie.SourceMovieID == nil || strings.TrimSpace(*movie.SourceMovieID) == "" {
			result.Skipped++
			continue
		}
		job, existing, err := repo.CreateSupplementMovieDetailJob(ctx, source, *movie.SourceMovieID)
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
			go runSupplementMovieDetailJob(job.ID, source, *movie.SourceMovieID)
		}
	}
	c.JSON(http.StatusAccepted, result)
}

func runSupplementFilmographyJob(jobID int64, actressID int, source string) {
	select {
	case supplementJobTokens <- struct{}{}:
		defer func() { <-supplementJobTokens }()
	default:
		_ = newSupplementRepository(pool).MarkSupplementJobFailed(context.Background(), jobID, errors.New("supplement job concurrency limit reached"))
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	repo := newSupplementRepository(pool)
	if err := repo.MarkSupplementJobRunning(ctx, jobID); err != nil {
		_ = repo.MarkSupplementJobFailed(context.Background(), jobID, err)
		return
	}

	if source != avbaseSourceName {
		_ = repo.MarkSupplementJobFailed(ctx, jobID, errors.New("unsupported supplement source: "+source))
		return
	}

	service := NewFilmographyService(NewAVBaseClient(), repo)
	result, err := service.SupplementActressFilmography(ctx, actressID)
	if err != nil {
		_ = repo.MarkSupplementJobFailed(ctx, jobID, err)
		return
	}
	_ = repo.MarkSupplementJobSucceeded(ctx, jobID, result)
}

func runSupplementMovieDetailJob(jobID int64, source, sourceMovieID string) {
	select {
	case supplementJobTokens <- struct{}{}:
		defer func() { <-supplementJobTokens }()
	default:
		_ = newSupplementRepository(pool).MarkSupplementJobFailed(context.Background(), jobID, errors.New("supplement job concurrency limit reached"))
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	repo := newSupplementRepository(pool)
	if err := repo.MarkSupplementJobRunning(ctx, jobID); err != nil {
		_ = repo.MarkSupplementJobFailed(context.Background(), jobID, err)
		return
	}
	provider, ok := newDetailProvider(source)
	if !ok {
		_ = repo.MarkSupplementJobFailed(ctx, jobID, errors.New("unsupported detail source: "+source))
		return
	}
	service := NewMovieDetailService(provider, repo)
	result, err := service.EnrichMovie(ctx, sourceMovieID)
	if err != nil {
		_ = repo.MarkSupplementJobFailed(ctx, jobID, err)
		return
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
		c.JSON(http.StatusBadRequest, gin.H{"error": "job is retryable only when it is a failed avbase actress_filmography or movie_detail job"})
		return
	}

	var newJob SupplementJob
	var existing bool
	if job.JobType == "movie_detail" && job.SourceMovieID != nil {
		newJob, existing, err = repo.CreateSupplementMovieDetailJob(ctx, job.Source, *job.SourceMovieID)
	} else {
		newJob, existing, err = repo.CreateSupplementJob(ctx, job.Source, job.JobType, *job.LocalActressID)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if shouldStartSupplementJob(newJob, existing) {
		if newJob.JobType == "movie_detail" && job.SourceMovieID != nil {
			go runSupplementMovieDetailJob(newJob.ID, job.Source, *job.SourceMovieID)
		} else {
			go runSupplementFilmographyJob(newJob.ID, *job.LocalActressID, job.Source)
		}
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
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		c.JSON(http.StatusNotFound, gin.H{"error": "actress not found"})
	case errors.Is(err, ErrActressNameMissing):
		c.JSON(http.StatusBadRequest, gin.H{"error": "actress has no usable name"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}
