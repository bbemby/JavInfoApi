package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
	"sync"
	"time"
)

const supplementJobWorkerCount = 2

var supplementJobWake = make(chan struct{}, 1)

type supplementJobWorkerGroup struct {
	done chan struct{}
}

func isRetryableSupplementJob(job SupplementJob) bool {
	if job.Status != "failed" {
		return false
	}
	if job.JobType == "actress_filmography" {
		if job.LocalActressID == nil {
			return false
		}
		_, ok := newFilmographyProvider(job.Source)
		return ok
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

func startSupplementJobWorkers(ctx context.Context, repo *supplementRepository, workerCount int) *supplementJobWorkerGroup {
	if workerCount < 1 {
		workerCount = 1
	}
	var wg sync.WaitGroup
	wg.Add(workerCount)
	for i := 0; i < workerCount; i++ {
		go func() {
			defer wg.Done()
			supplementJobWorker(ctx, repo)
		}()
	}
	group := &supplementJobWorkerGroup{done: make(chan struct{})}
	go func() {
		wg.Wait()
		close(group.done)
	}()
	notifySupplementJobWorkers()
	return group
}

func (g *supplementJobWorkerGroup) Wait() {
	if g == nil {
		return
	}
	<-g.done
}

func (g *supplementJobWorkerGroup) WaitContext(ctx context.Context) bool {
	if g == nil {
		return true
	}
	select {
	case <-g.done:
		return true
	case <-ctx.Done():
		return false
	}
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
		if ctx.Err() != nil {
			_ = deferInterruptedSupplementJob(repo, job.ID)
			return
		}
		if next := supplementSourceHealth.NextAvailableAt(job.Source); next != nil && !isAllSource(job.Source) {
			_ = repo.DeferSupplementJob(ctx, job.ID, *next, "source is paused or cooling down")
			continue
		}
		runClaimedSupplementJob(ctx, job)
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

func runClaimedSupplementJob(ctx context.Context, job SupplementJob) {
	switch job.JobType {
	case "actress_filmography":
		if job.LocalActressID == nil {
			_ = newSupplementRepository(pool).MarkSupplementJobFailed(context.Background(), job.ID, errors.New("actress_filmography job has no local_actress_id"))
			return
		}
		runSupplementFilmographyJob(ctx, job.ID, *job.LocalActressID, job.Source)
	case "movie_detail":
		if job.SourceMovieID == nil || strings.TrimSpace(*job.SourceMovieID) == "" {
			_ = newSupplementRepository(pool).MarkSupplementJobFailed(context.Background(), job.ID, errors.New("movie_detail job has no source_movie_id"))
			return
		}
		runSupplementMovieDetailJob(ctx, job.ID, job.Source, *job.SourceMovieID)
	case gfriendsAvatarSyncJobType:
		if job.Source != gfriendsSourceName {
			_ = newSupplementRepository(pool).MarkSupplementJobFailed(context.Background(), job.ID, errors.New("unsupported avatar sync source: "+job.Source))
			return
		}
		runGfriendsAvatarSyncJob(ctx, job.ID)
	default:
		_ = newSupplementRepository(pool).MarkSupplementJobFailed(context.Background(), job.ID, errors.New("unsupported supplement job type: "+job.JobType))
	}
}

func runSupplementFilmographyJob(parentCtx context.Context, jobID int64, actressID int, source string) {
	ctx, cancel := context.WithTimeout(parentCtx, 10*time.Minute)
	defer cancel()

	repo := newSupplementRepository(pool)
	if supplementSourceHealth.IsCoolingDown(source) {
		err := coolingDownSourceError(source)
		_ = markSupplementJobFailed(repo, jobID, err)
		return
	}

	provider, ok := newFilmographyProvider(source)
	if !ok {
		_ = markSupplementJobFailed(repo, jobID, errors.New("unsupported supplement source: "+source))
		return
	}

	service := NewFilmographyService(provider, repo)
	result, err := service.SupplementActressFilmography(ctx, actressID)
	if err != nil {
		if isSupplementJobShutdownCancellation(parentCtx, err) {
			_ = deferInterruptedSupplementJob(repo, jobID)
			return
		}
		// Only a real outage degrades the source; a "no actress / no works" miss
		// must not ban a library that simply lacks this actress.
		if shouldRecordSupplementSourceFailure(err) {
			supplementSourceHealth.RecordFailure(source, err)
		}
		_ = markSupplementJobFailed(repo, jobID, err)
		return
	}
	supplementSourceHealth.RecordSuccess(source)
	_ = markSupplementFilmographyJobSucceeded(repo, jobID, result)
}

func runSupplementMovieDetailJob(parentCtx context.Context, jobID int64, source, sourceMovieID string) {
	ctx, cancel := context.WithTimeout(parentCtx, 5*time.Minute)
	defer cancel()

	repo := newSupplementRepository(pool)
	if !supportsDetailJobSource(source) {
		_ = markSupplementJobFailed(repo, jobID, errors.New("unsupported detail source: "+source))
		return
	}
	if isAllSource(source) {
		if next := nextAllDetailSourcesAvailableAt(allDetailProviderSources()); next != nil {
			_ = repo.DeferSupplementJob(ctx, jobID, *next, "all detail sources are cooling down")
			return
		}
	}
	if !isAllSource(source) && supplementSourceHealth.IsCoolingDown(source) {
		err := coolingDownSourceError(source)
		_ = markSupplementJobFailed(repo, jobID, err)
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
		if isSupplementJobShutdownCancellation(parentCtx, err) {
			_ = deferInterruptedSupplementJob(repo, jobID)
			return
		}
		if !isAllSource(source) && shouldRecordSupplementSourceFailure(err) {
			supplementSourceHealth.RecordFailure(source, err)
		}
		_ = markSupplementJobFailed(repo, jobID, err)
		return
	}
	if !isAllSource(source) {
		supplementSourceHealth.RecordSuccess(source)
	}
	_ = markSupplementMovieDetailJobSucceeded(repo, jobID, result)
}

func nextAllDetailSourcesAvailableAt(sources []string) *time.Time {
	if len(sources) == 0 {
		return nil
	}
	var next *time.Time
	for _, source := range sources {
		source = normalizeSourceName(source)
		if source == "" {
			continue
		}
		availableAt := supplementSourceHealth.NextAvailableAt(source)
		if availableAt == nil {
			return nil
		}
		if next == nil || availableAt.Before(*next) {
			copied := *availableAt
			next = &copied
		}
	}
	return next
}

func deferInterruptedSupplementJob(repo *supplementRepository, jobID int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return repo.DeferSupplementJob(ctx, jobID, time.Now().UTC(), "server shutdown interrupted supplement job")
}

func isSupplementJobShutdownCancellation(parentCtx context.Context, err error) bool {
	if parentCtx == nil || parentCtx.Err() == nil {
		return false
	}
	return isContextCancellationError(err)
}

func markSupplementJobFailed(repo *supplementRepository, jobID int64, jobErr error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return repo.MarkSupplementJobFailed(ctx, jobID, jobErr)
}

func markSupplementFilmographyJobSucceeded(repo *supplementRepository, jobID int64, result *SupplementFilmographyResult) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return repo.MarkSupplementJobSucceeded(ctx, jobID, result)
}

func markSupplementMovieDetailJobSucceeded(repo *supplementRepository, jobID int64, result *MovieDetailResult) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return repo.MarkSupplementMovieDetailJobSucceeded(ctx, jobID, result)
}
