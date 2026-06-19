package main

import (
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"net/http"
	"time"
)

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
		ErrorProvider:  c.Query("error_provider"),
		ErrorReason:    c.Query("error_reason"),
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
		c.JSON(http.StatusBadRequest, gin.H{"error": "job is retryable only when it is a failed actress_filmography job for an implemented 鸡源 or a failed supported movie_detail job"})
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
