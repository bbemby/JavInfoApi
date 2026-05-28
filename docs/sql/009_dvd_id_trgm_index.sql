-- Speed up fallback dvd_id ILIKE searches while preserving fuzzy lookup behavior.

CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX IF NOT EXISTS idx_derived_video_dvd_id_trgm
    ON derived_video USING gin (dvd_id gin_trgm_ops);

ANALYZE derived_video;
