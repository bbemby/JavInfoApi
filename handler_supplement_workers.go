package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
	"time"
)

const supplementJobWorkerCount = 2

var supplementJobWake = make(chan struct{}, 1)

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
