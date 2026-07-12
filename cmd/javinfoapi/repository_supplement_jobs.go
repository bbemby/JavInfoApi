package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (r *supplementRepository) CreateSupplementJob(ctx context.Context, source, jobType string, actressID int) (SupplementJob, bool, error) {
	if existing, err := r.GetActiveSupplementJob(ctx, source, jobType, actressID); err == nil {
		return existing, true, nil
	} else if err != pgx.ErrNoRows {
		return SupplementJob{}, false, err
	}

	job, err := scanSupplementJob(r.pool.QueryRow(ctx, `
		INSERT INTO source_fetch_jobs (source, job_type, local_actress_id, status, created_at)
		VALUES ($1,$2,$3,'queued',NOW())
		RETURNING id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
	`, source, jobType, actressID))
	if err != nil {
		if existing, existingErr := r.GetActiveSupplementJob(ctx, source, jobType, actressID); existingErr == nil {
			return existing, true, nil
		}
	}
	return job, false, err
}

func (r *supplementRepository) CreateSupplementMovieDetailJob(ctx context.Context, source, sourceMovieID string, localActressID int) (SupplementJob, bool, error) {
	if existing, err := r.GetActiveSupplementMovieDetailJob(ctx, source, sourceMovieID); err == nil {
		updated, updateErr := r.ensureSupplementJobLocalActressID(ctx, existing, localActressID)
		if updateErr != nil {
			return SupplementJob{}, false, updateErr
		}
		return updated, true, nil
	} else if err != pgx.ErrNoRows {
		return SupplementJob{}, false, err
	}

	job, err := scanSupplementJob(r.pool.QueryRow(ctx, `
		INSERT INTO source_fetch_jobs (source, job_type, local_actress_id, source_movie_id, status, created_at)
		VALUES ($1,'movie_detail',NULLIF($3, 0),$2,'queued',NOW())
		RETURNING id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
	`, source, sourceMovieID, localActressID))
	if err != nil {
		if existing, existingErr := r.GetActiveSupplementMovieDetailJob(ctx, source, sourceMovieID); existingErr == nil {
			updated, updateErr := r.ensureSupplementJobLocalActressID(ctx, existing, localActressID)
			if updateErr != nil {
				return SupplementJob{}, false, updateErr
			}
			return updated, true, nil
		}
	}
	return job, false, err
}

func (r *supplementRepository) ensureSupplementJobLocalActressID(ctx context.Context, job SupplementJob, localActressID int) (SupplementJob, error) {
	if localActressID <= 0 || job.LocalActressID != nil {
		return job, nil
	}
	return r.setSupplementJobLocalActressID(ctx, job.ID, localActressID)
}

func (r *supplementRepository) CreateGfriendsAvatarSyncJob(ctx context.Context) (SupplementJob, bool, error) {
	if existing, err := r.GetActiveSupplementGlobalJob(ctx, gfriendsSourceName, gfriendsAvatarSyncJobType, gfriendsAvatarSyncJobKey); err == nil {
		return existing, true, nil
	} else if err != pgx.ErrNoRows {
		return SupplementJob{}, false, err
	}

	job, err := scanSupplementJob(r.pool.QueryRow(ctx, `
		INSERT INTO source_fetch_jobs (source, job_type, source_movie_id, status, created_at)
		VALUES ($1,$2,$3,'queued',NOW())
		RETURNING id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
	`, gfriendsSourceName, gfriendsAvatarSyncJobType, gfriendsAvatarSyncJobKey))
	if err != nil {
		if existing, existingErr := r.GetActiveSupplementGlobalJob(ctx, gfriendsSourceName, gfriendsAvatarSyncJobType, gfriendsAvatarSyncJobKey); existingErr == nil {
			return existing, true, nil
		}
	}
	return job, false, err
}

func (r *supplementRepository) setSupplementJobLocalActressID(ctx context.Context, jobID int64, localActressID int) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		UPDATE source_fetch_jobs
		SET local_actress_id = COALESCE(local_actress_id, NULLIF($2, 0))
		WHERE id = $1
		RETURNING id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
	`, jobID, localActressID))
}

func (r *supplementRepository) GetActiveSupplementJob(ctx context.Context, source, jobType string, actressID int) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
		FROM source_fetch_jobs
		WHERE source = $1 AND job_type = $2 AND local_actress_id = $3 AND status IN ('queued', 'running')
		ORDER BY created_at DESC, id DESC
		LIMIT 1
	`, source, jobType, actressID))
}

func (r *supplementRepository) GetActiveSupplementMovieDetailJob(ctx context.Context, source, sourceMovieID string) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
		FROM source_fetch_jobs
		WHERE source = $1 AND job_type = 'movie_detail' AND source_movie_id = $2 AND status IN ('queued', 'running')
		ORDER BY created_at DESC, id DESC
		LIMIT 1
	`, source, sourceMovieID))
}

func (r *supplementRepository) GetActiveSupplementGlobalJob(ctx context.Context, source, jobType, sourceMovieID string) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
		FROM source_fetch_jobs
		WHERE source = $1 AND job_type = $2 AND source_movie_id = $3 AND status IN ('queued', 'running')
		ORDER BY created_at DESC, id DESC
		LIMIT 1
	`, source, jobType, sourceMovieID))
}

func (r *supplementRepository) ClaimNextSupplementJob(ctx context.Context) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		WITH next_job AS (
			SELECT id
			FROM source_fetch_jobs
			WHERE status = 'queued' AND next_run_at <= NOW()
			ORDER BY next_run_at ASC, created_at ASC, id ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		UPDATE source_fetch_jobs jobs
		SET status = 'running',
			started_at = COALESCE(started_at, NOW()),
			finished_at = NULL,
			last_error = NULL,
			attempt_count = attempt_count + 1
		FROM next_job
		WHERE jobs.id = next_job.id
		RETURNING jobs.id, jobs.source, jobs.job_type, jobs.local_actress_id, jobs.source_actor_id,
			jobs.source_actor_name, jobs.source_movie_id, jobs.status, jobs.started_at, jobs.finished_at,
			jobs.last_error, jobs.total_found, jobs.inserted_count, jobs.updated_count,
			jobs.supplement_created, jobs.matched_r18, jobs.resolved_refreshed, jobs.attempt_count,
			jobs.next_run_at, jobs.created_at
	`))
}

func (r *supplementRepository) NextQueuedSupplementJobRunAt(ctx context.Context) (*time.Time, error) {
	var nextRunAt *time.Time
	err := r.pool.QueryRow(ctx, `
		SELECT MIN(next_run_at)
		FROM source_fetch_jobs
		WHERE status = 'queued'
	`).Scan(&nextRunAt)
	if err != nil {
		return nil, err
	}
	return nextRunAt, nil
}

func (r *supplementRepository) MarkSupplementJobRunning(ctx context.Context, jobID int64) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'running', started_at = COALESCE(started_at, NOW()), last_error = NULL
		WHERE id = $1 AND status = 'queued'
	`, jobID)
	return err
}

func (r *supplementRepository) MarkSupplementJobSucceeded(ctx context.Context, jobID int64, result *SupplementFilmographyResult) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'succeeded', finished_at = NOW(), source_actor_name = $2,
			total_found = $3, inserted_count = $4, updated_count = $5,
			supplement_created = $6, matched_r18 = $7, resolved_refreshed = $8, last_error = NULL
		WHERE id = $1 AND status = 'running'
	`, jobID, result.ActressName, result.TotalFound, result.SourceInserted, result.SourceUpdated,
		result.SupplementCreated, result.MatchedR18, result.ResolvedRefreshed)
	return err
}

func (r *supplementRepository) MarkSupplementMovieDetailJobSucceeded(ctx context.Context, jobID int64, result *MovieDetailResult) error {
	totalFound := result.TotalFound
	if totalFound <= 0 {
		totalFound = 1
	}
	insertedCount := len(result.Details)
	if insertedCount == 0 {
		insertedCount = 1
	}
	warning := movieDetailResultWarning(result)
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'succeeded', finished_at = NOW(), source_movie_id = $2,
			total_found = $4, inserted_count = $5, updated_count = 0,
			supplement_created = 0, matched_r18 = 0, resolved_refreshed = $3, last_error = $6
		WHERE id = $1 AND status = 'running'
	`, jobID, result.SourceMovieID, result.ResolvedRefreshed, totalFound, insertedCount, nullableTruncatedString(warning, 4000))
	return err
}

func (r *supplementRepository) MarkGfriendsAvatarSyncJobSucceeded(ctx context.Context, jobID int64, totalFound, insertedCount, updatedCount, validCount int) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'succeeded', finished_at = NOW(),
			total_found = $2, inserted_count = $3, updated_count = $4,
			supplement_created = 0, matched_r18 = $5, resolved_refreshed = 0, last_error = NULL
		WHERE id = $1 AND status = 'running'
	`, jobID, totalFound, insertedCount, updatedCount, validCount)
	return err
}

func (r *supplementRepository) MarkSupplementJobFailed(ctx context.Context, jobID int64, jobErr error) error {
	errorText := truncateString(jobErr.Error(), 4000)
	if isRetryableSupplementJobError(jobErr) {
		result, err := r.pool.Exec(ctx, `
			UPDATE source_fetch_jobs
			SET status = 'queued',
				finished_at = NULL,
				started_at = NULL,
				last_error = $2,
				next_run_at = NOW() + ($3 * INTERVAL '1 second')
			WHERE id = $1 AND status = 'running' AND attempt_count < $4
		`, jobID, errorText, int64(supplementJobRetryDelay(jobErr).Seconds()), supplementJobMaxAttempts)
		if err != nil {
			return err
		}
		if result.RowsAffected() > 0 {
			return nil
		}
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'failed', finished_at = NOW(), last_error = $2
		WHERE id = $1 AND status IN ('queued', 'running')
	`, jobID, errorText)
	return err
}

func (r *supplementRepository) DeferSupplementJob(ctx context.Context, jobID int64, runAfter time.Time, reason string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'queued',
			started_at = NULL,
			finished_at = NULL,
			last_error = $2,
			next_run_at = $3,
			attempt_count = GREATEST(attempt_count - 1, 0)
		WHERE id = $1 AND status = 'running'
	`, jobID, truncateString(reason, 4000), runAfter)
	return err
}

func (r *supplementRepository) MarkStaleActiveSupplementJobsFailed(ctx context.Context, olderThan time.Duration) (int, error) {
	result, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'failed', finished_at = NOW(), last_error = 'stale active supplement job recovered'
		WHERE status = 'running' AND COALESCE(started_at, created_at) < NOW() - ($1 * INTERVAL '1 second')
	`, int64(olderThan.Seconds()))
	if err != nil {
		return 0, err
	}
	return int(result.RowsAffected()), nil
}

func (r *supplementRepository) RequeueStaleActiveSupplementJobs(ctx context.Context, olderThan time.Duration) (int, error) {
	result, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'queued',
			started_at = NULL,
			finished_at = NULL,
			next_run_at = NOW(),
			last_error = 'stale active supplement job requeued after process restart'
		WHERE status = 'running' AND COALESCE(started_at, created_at) < NOW() - ($1 * INTERVAL '1 second')
	`, int64(olderThan.Seconds()))
	if err != nil {
		return 0, err
	}
	return int(result.RowsAffected()), nil
}

func (r *supplementRepository) MarkSupplementJobCanceled(ctx context.Context, jobID int64) error {
	result, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'failed', finished_at = NOW(), last_error = 'canceled by supplement admin'
		WHERE id = $1 AND status IN ('queued', 'running')
	`, jobID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (r *supplementRepository) GetSupplementJob(ctx context.Context, jobID int64) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
		FROM source_fetch_jobs
		WHERE id = $1
	`, jobID))
}

func (r *supplementRepository) ListSupplementJobs(ctx context.Context, q SupplementJobQuery) ([]SupplementJob, int, error) {
	whereClause, args, argIndex := supplementJobListWhereClause(q)

	var totalCount int
	if err := r.pool.QueryRow(ctx, "SELECT COUNT(*) FROM source_fetch_jobs "+whereClause, args...).Scan(&totalCount); err != nil {
		return nil, 0, err
	}

	offset := (q.Page - 1) * q.PageSize
	args = append(args, q.PageSize, offset)
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
		FROM source_fetch_jobs
		%s
		ORDER BY created_at DESC, id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argIndex, argIndex+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	jobs := []SupplementJob{}
	for rows.Next() {
		job, err := scanSupplementJob(rows)
		if err != nil {
			return nil, 0, err
		}
		jobs = append(jobs, job)
	}
	return jobs, totalCount, rows.Err()
}

func supplementJobListWhereClause(q SupplementJobQuery) (string, []interface{}, int) {
	whereClause := "WHERE 1=1"
	args := []interface{}{}
	argIndex := 1
	if q.Source != "" {
		whereClause += fmt.Sprintf(" AND source = $%d", argIndex)
		args = append(args, q.Source)
		argIndex++
	}
	if q.Status != "" {
		whereClause += fmt.Sprintf(" AND status = $%d", argIndex)
		args = append(args, q.Status)
		argIndex++
	}
	if q.LocalActressID > 0 {
		whereClause += fmt.Sprintf(" AND local_actress_id = $%d", argIndex)
		args = append(args, q.LocalActressID)
		argIndex++
	}
	if errorProvider := normalizeSourceName(q.ErrorProvider); errorProvider != "" {
		whereClause += fmt.Sprintf(" AND COALESCE(last_error, '') ~* $%d", argIndex)
		args = append(args, fmt.Sprintf("(^|[:;]\\s*)%s:", regexp.QuoteMeta(errorProvider)))
		argIndex++
	}
	if errorReasonPattern := supplementJobErrorReasonPattern(q.ErrorReason); errorReasonPattern != "" {
		whereClause += fmt.Sprintf(" AND COALESCE(last_error, '') ~* $%d", argIndex)
		args = append(args, errorReasonPattern)
		argIndex++
	}
	return whereClause, args, argIndex
}

func supplementJobErrorReasonPattern(reason string) string {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "concurrency_limit":
		return "concurrency limit"
	case "source_schema":
		return "cannot unmarshal|low quality detail"
	case "write_error":
		return "sqlstate|not-null constraint|null value in column"
	case "source_unavailable":
		return "temporarily unavailable|source health control|cloudflare"
	case "low_confidence":
		return "no high-confidence|identity_unknown"
	case "request_failed":
		return "request failed|not found|forbidden|403|404"
	case "other":
		return "^(?!(.*(concurrency limit|cannot unmarshal|low quality detail|sqlstate|not-null constraint|null value in column|temporarily unavailable|source health control|cloudflare|no high-confidence|identity_unknown|request failed|not found|forbidden|403|404))).*$"
	default:
		return ""
	}
}

func (r *supplementRepository) GetSupplementActressStatus(ctx context.Context, actressID int, source string) (SupplementActressStatus, error) {
	status := SupplementActressStatus{ActressID: actressID, Source: source}

	lastJob, err := scanSupplementJob(r.pool.QueryRow(ctx, `
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
		FROM source_fetch_jobs
		WHERE local_actress_id = $1 AND source = $2 AND job_type = 'actress_filmography'
		ORDER BY created_at DESC, id DESC
		LIMIT 1
	`, actressID, source))
	if err != nil && err != pgx.ErrNoRows {
		return status, err
	}
	if err == nil {
		status.LastJob = &lastJob
	}

	if err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*), MAX(fetched_at)
		FROM source_filmography_items
		WHERE local_actress_id = $1 AND source = $2
	`, actressID, source).Scan(&status.SourceItems, &status.LastFetchedAt); err != nil {
		return status, err
	}

	if err := r.pool.QueryRow(ctx, `
		SELECT
			COUNT(DISTINCT sm.id),
			COUNT(DISTINCT sm.id) FILTER (WHERE sm.matched_content_id IS NOT NULL),
			COUNT(DISTINCT sm.id) FILTER (WHERE sm.matched_content_id IS NULL)
		FROM supplement_movies sm
		JOIN supplement_movie_actresses sma ON sma.supplement_movie_id = sm.id
		WHERE sma.local_actress_id = $1 AND sma.source = $2
	`, actressID, source).Scan(&status.SupplementMovies, &status.MatchedR18, &status.SupplementOnly); err != nil {
		return status, err
	}

	if err := r.pool.QueryRow(ctx, `
		SELECT COUNT(DISTINCT resolved_id)
		FROM resolved_video_actresses
		WHERE local_actress_id = $1
	`, actressID).Scan(&status.ResolvedVideos); err != nil {
		return status, err
	}

	return status, nil
}
