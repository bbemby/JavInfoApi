package main

import (
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strconv"
	"strings"
	"time"
)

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
