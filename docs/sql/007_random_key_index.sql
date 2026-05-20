-- Stable random key for low-cost random discovery queries.
-- The key is deterministic from the video identity, so imports can rebuild it
-- without application-side backfills.

ALTER TABLE derived_video
    ADD COLUMN IF NOT EXISTS random_key DOUBLE PRECISION
    GENERATED ALWAYS AS (
        ((('x' || substr(md5(content_id || ':' || COALESCE(service_code, '')), 1, 13))::bit(52)::bigint)::double precision
            / 4503599627370496.0)
    ) STORED;

CREATE INDEX IF NOT EXISTS idx_derived_video_random_key_content
    ON derived_video(random_key, content_id);

ANALYZE derived_video;
