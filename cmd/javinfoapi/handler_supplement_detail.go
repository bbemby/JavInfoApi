package main

import (
	"context"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"time"
)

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
		// Only a real outage degrades the source; a "no actress / no works" miss
		// must not ban a library that simply lacks this actress.
		if shouldRecordSupplementSourceFailure(err) {
			supplementSourceHealth.RecordFailure(source, err)
		}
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

	sources, ok := filmographyJobSourcesFor(c.DefaultQuery("source", allSourceName))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported supplement source: " + c.DefaultQuery("source", allSourceName)})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	repo := newSupplementRepository(pool)
	results := make([]SupplementJobStartResult, 0, len(sources))
	startWorkers := false
	for _, source := range sources {
		job, existing, err := repo.CreateSupplementJob(ctx, source, "actress_filmography", id)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if shouldStartSupplementJob(job, existing) {
			startWorkers = true
		}
		results = append(results, SupplementJobStartResult{JobID: job.ID, Status: job.Status, Existing: existing, Source: source})
	}

	if startWorkers {
		notifySupplementJobWorkers()
	}

	// Back-compat: a single-source request keeps the flat shape; multi-source
	// (source=all) returns the per-source list under "jobs".
	if len(results) == 1 {
		c.JSON(http.StatusAccepted, results[0])
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"jobs": results})
}

func getSupplementActressCoverage(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	coverage, err := newSupplementRepository(pool).GetSupplementActressCoverage(ctx, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, coverage)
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
