-- Allow multiple concurrent movie_detail jobs for the same actress.
--
-- idx_source_fetch_jobs_active_actress was intended to keep at most one active
-- actress_filmography fetch per (source, actress). Because it keys on job_type
-- generically, it also matched movie_detail jobs and rejected the 2nd detail
-- job for the same actress with a unique-constraint violation (23505), which
-- 500'd the whole detail-jobs/batch request. Per-movie dedup for detail jobs is
-- already enforced by idx_source_fetch_jobs_active_movie_detail, so scope the
-- per-actress uniqueness to exclude movie_detail.

DROP INDEX IF EXISTS idx_source_fetch_jobs_active_actress;

CREATE UNIQUE INDEX IF NOT EXISTS idx_source_fetch_jobs_active_actress
    ON source_fetch_jobs(source, job_type, local_actress_id)
    WHERE status IN ('queued', 'running')
      AND local_actress_id IS NOT NULL
      AND job_type <> 'movie_detail';
