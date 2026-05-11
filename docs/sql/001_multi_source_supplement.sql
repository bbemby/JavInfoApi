-- Multi-source supplement MVP schema.
-- r18.dev derived_* tables remain read-only inputs.

CREATE TABLE IF NOT EXISTS source_fetch_jobs (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL,
    job_type TEXT NOT NULL,
    local_actress_id INTEGER,
    source_actor_id TEXT,
    source_actor_name TEXT,
    source_movie_id TEXT,
    status TEXT NOT NULL DEFAULT 'queued',
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    last_error TEXT,
    total_found INTEGER NOT NULL DEFAULT 0,
    inserted_count INTEGER NOT NULL DEFAULT 0,
    updated_count INTEGER NOT NULL DEFAULT 0,
    supplement_created INTEGER NOT NULL DEFAULT 0,
    matched_r18 INTEGER NOT NULL DEFAULT 0,
    resolved_refreshed INTEGER NOT NULL DEFAULT 0,
    attempt_count INTEGER NOT NULL DEFAULT 0,
    next_run_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE source_fetch_jobs
    ADD COLUMN IF NOT EXISTS supplement_created INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS matched_r18 INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS resolved_refreshed INTEGER NOT NULL DEFAULT 0;

ALTER TABLE source_fetch_jobs
    ADD COLUMN IF NOT EXISTS source_movie_id TEXT;

ALTER TABLE source_fetch_jobs
    ADD COLUMN IF NOT EXISTS attempt_count INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS next_run_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

ALTER TABLE source_fetch_jobs
    ALTER COLUMN status SET DEFAULT 'queued';

CREATE INDEX IF NOT EXISTS idx_source_fetch_jobs_actor
    ON source_fetch_jobs(source, job_type, local_actress_id, created_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_source_fetch_jobs_active_actress
    ON source_fetch_jobs(source, job_type, local_actress_id)
    WHERE status IN ('queued', 'running') AND local_actress_id IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_source_fetch_jobs_active_movie_detail
    ON source_fetch_jobs(source, job_type, source_movie_id)
    WHERE status IN ('queued', 'running') AND source_movie_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_source_fetch_jobs_queued_claim
    ON source_fetch_jobs(status, next_run_at ASC, created_at ASC, id ASC)
    WHERE status = 'queued';

CREATE INDEX IF NOT EXISTS idx_source_fetch_jobs_queued_ready
    ON source_fetch_jobs(next_run_at ASC, created_at ASC, id ASC)
    WHERE status = 'queued';

CREATE TABLE IF NOT EXISTS supplement_source_health (
    source TEXT PRIMARY KEY,
    runtime_status TEXT NOT NULL DEFAULT 'unknown',
    success_count INTEGER NOT NULL DEFAULT 0,
    failure_count INTEGER NOT NULL DEFAULT 0,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    last_success_at TIMESTAMPTZ,
    last_failure_at TIMESTAMPTZ,
    last_error_type TEXT,
    last_error TEXT,
    cooldown_until TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS provider_smoke_runs (
    id BIGSERIAL PRIMARY KEY,
    generated_at TIMESTAMPTZ NOT NULL,
    total INTEGER NOT NULL DEFAULT 0,
    ok_count INTEGER NOT NULL DEFAULT 0,
    failed_count INTEGER NOT NULL DEFAULT 0,
    request JSONB NOT NULL DEFAULT '{}'::jsonb,
    response JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_provider_smoke_runs_created
    ON provider_smoke_runs(created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS source_filmography_items (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL,
    local_actress_id INTEGER,
    source_actor_id TEXT,
    source_actor_name TEXT,
    source_movie_id TEXT NOT NULL,
    source_url TEXT,
    raw_number TEXT,
    normalized_number TEXT,
    title TEXT,
    release_date DATE,
    actor_names TEXT[] NOT NULL DEFAULT '{}',
    raw_data JSONB,
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source, source_actor_id, source_movie_id)
);

CREATE INDEX IF NOT EXISTS idx_source_filmography_local_actress
    ON source_filmography_items(local_actress_id);

CREATE INDEX IF NOT EXISTS idx_source_filmography_normalized_number
    ON source_filmography_items(normalized_number);

CREATE TABLE IF NOT EXISTS source_movie_details (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL,
    source_movie_id TEXT NOT NULL,
    source_url TEXT,
    raw_number TEXT,
    normalized_number TEXT,
    title TEXT,
    release_date DATE,
    runtime_mins INTEGER,
    cover_url TEXT,
    maker_name TEXT,
    label_name TEXT,
    series_name TEXT,
    genres TEXT[] NOT NULL DEFAULT '{}',
    actor_names TEXT[] NOT NULL DEFAULT '{}',
    sample_image_urls TEXT[] NOT NULL DEFAULT '{}',
    raw_data JSONB,
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source, source_movie_id)
);

CREATE INDEX IF NOT EXISTS idx_source_movie_details_normalized_number
    ON source_movie_details(normalized_number);

CREATE TABLE IF NOT EXISTS supplement_movies (
    id BIGSERIAL PRIMARY KEY,
    canonical_number TEXT,
    title TEXT,
    release_date DATE,
    cover_url TEXT,
    matched_content_id TEXT,
    status TEXT NOT NULL DEFAULT 'candidate',
    confidence NUMERIC(4, 3) NOT NULL DEFAULT 0.500,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE supplement_movies
    ADD COLUMN IF NOT EXISTS number_family TEXT,
    ADD COLUMN IF NOT EXISTS match_status TEXT NOT NULL DEFAULT 'candidate',
    ADD COLUMN IF NOT EXISTS match_reason TEXT;

UPDATE supplement_movies
SET match_status = CASE
        WHEN matched_content_id IS NOT NULL THEN 'matched_r18'
        WHEN status = 'manual_ignored' THEN 'manual_ignored'
        WHEN status = 'candidate' THEN 'candidate'
        ELSE 'supplement_only'
    END
WHERE match_status IS NULL
   OR match_status = ''
   OR matched_content_id IS NOT NULL
   OR (status = 'manual_ignored' AND match_status <> 'manual_ignored');

CREATE UNIQUE INDEX IF NOT EXISTS uq_supplement_movies_canonical_number
    ON supplement_movies(canonical_number)
    WHERE canonical_number IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_supplement_movies_matched_content_id
    ON supplement_movies(matched_content_id);

CREATE INDEX IF NOT EXISTS idx_supplement_movies_match_status
    ON supplement_movies(match_status);

CREATE TABLE IF NOT EXISTS supplement_movie_match_candidates (
    id BIGSERIAL PRIMARY KEY,
    supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
    candidate_content_id TEXT NOT NULL,
    score NUMERIC(5, 2) NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'candidate',
    reasons_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (supplement_movie_id, candidate_content_id)
);

CREATE INDEX IF NOT EXISTS idx_supplement_match_candidates_movie
    ON supplement_movie_match_candidates(supplement_movie_id, status, score DESC);

CREATE TABLE IF NOT EXISTS supplement_movie_manual_actions (
    id BIGSERIAL PRIMARY KEY,
    supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
    action TEXT NOT NULL,
    content_id TEXT,
    previous_status TEXT,
    previous_content_id TEXT,
    reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_supplement_manual_actions_movie
    ON supplement_movie_manual_actions(supplement_movie_id, created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS supplement_movie_identities (
    id BIGSERIAL PRIMARY KEY,
    supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
    source TEXT NOT NULL,
    source_movie_id TEXT NOT NULL,
    source_product_id TEXT,
    source_url TEXT,
    raw_number TEXT,
    normalized_number TEXT,
    confidence NUMERIC(4, 3) NOT NULL DEFAULT 0.500,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source, source_movie_id)
);

CREATE INDEX IF NOT EXISTS idx_supplement_identities_number
    ON supplement_movie_identities(normalized_number);

CREATE TABLE IF NOT EXISTS supplement_movie_actresses (
    id BIGSERIAL PRIMARY KEY,
    supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
    local_actress_id INTEGER,
    source TEXT NOT NULL,
    source_actor_id TEXT,
    actress_name TEXT NOT NULL,
    ordinality INTEGER,
    actor_identity_key TEXT GENERATED ALWAYS AS (COALESCE(source_actor_id, actress_name)) STORED,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (supplement_movie_id, source, actor_identity_key)
);

CREATE INDEX IF NOT EXISTS idx_supplement_actresses_local_actress
    ON supplement_movie_actresses(local_actress_id);

CREATE TABLE IF NOT EXISTS supplement_movie_field_values (
    id BIGSERIAL PRIMARY KEY,
    supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
    field_name TEXT NOT NULL,
    field_value TEXT NOT NULL,
    source TEXT NOT NULL,
    confidence NUMERIC(4, 3) NOT NULL DEFAULT 0.500,
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (supplement_movie_id, field_name, source)
);

CREATE INDEX IF NOT EXISTS idx_supplement_field_values_movie_field
    ON supplement_movie_field_values(supplement_movie_id, field_name);

CREATE TABLE IF NOT EXISTS resolved_videos (
    resolved_id TEXT PRIMARY KEY,
    primary_content_id TEXT,
    supplement_movie_id BIGINT,
    canonical_number TEXT,
    dvd_id TEXT,
    title_en TEXT,
    title_ja TEXT,
    runtime_mins INTEGER,
    release_date DATE,
    jacket_thumb_url TEXT,
    jacket_full_url TEXT,
    sample_url TEXT,
    maker_name TEXT,
    label_name TEXT,
    series_name TEXT,
    service_code TEXT,
    data_origin TEXT NOT NULL,
    completeness_score INTEGER NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_resolved_videos_content_id
    ON resolved_videos(primary_content_id);

CREATE INDEX IF NOT EXISTS idx_resolved_videos_supplement_movie
    ON resolved_videos(supplement_movie_id);

CREATE INDEX IF NOT EXISTS idx_resolved_videos_release_date
    ON resolved_videos(release_date DESC NULLS LAST, resolved_id DESC);

CREATE INDEX IF NOT EXISTS idx_resolved_videos_canonical_number
    ON resolved_videos(canonical_number);

CREATE TABLE IF NOT EXISTS resolved_video_actresses (
    resolved_id TEXT NOT NULL REFERENCES resolved_videos(resolved_id) ON DELETE CASCADE,
    local_actress_id INTEGER,
    actress_name TEXT NOT NULL,
    ordinality INTEGER,
    source TEXT NOT NULL,
    PRIMARY KEY (resolved_id, source, actress_name)
);

CREATE INDEX IF NOT EXISTS idx_resolved_video_actresses_local_actress
    ON resolved_video_actresses(local_actress_id, resolved_id);
