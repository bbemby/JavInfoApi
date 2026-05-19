-- Enable stable trigram indexes for ILIKE-heavy search paths.
-- 002_api_performance_indexes.sql can skip these when pg_trgm is absent, so this
-- follow-up migration creates the extension and backfills the same indexes.

CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX IF NOT EXISTS idx_derived_video_title_en_trgm
    ON derived_video USING gin (title_en gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_video_title_ja_trgm
    ON derived_video USING gin (title_ja gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_video_comment_en_trgm
    ON derived_video USING gin (comment_en gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_video_comment_ja_trgm
    ON derived_video USING gin (comment_ja gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_actress_name_romaji_trgm
    ON derived_actress USING gin (name_romaji gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_actress_name_kanji_trgm
    ON derived_actress USING gin (name_kanji gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_actress_name_kana_trgm
    ON derived_actress USING gin (name_kana gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_maker_name_en_trgm
    ON derived_maker USING gin (name_en gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_maker_name_ja_trgm
    ON derived_maker USING gin (name_ja gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_series_name_en_trgm
    ON derived_series USING gin (name_en gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_series_name_ja_trgm
    ON derived_series USING gin (name_ja gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_label_name_en_trgm
    ON derived_label USING gin (name_en gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_label_name_ja_trgm
    ON derived_label USING gin (name_ja gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_category_name_en_trgm
    ON derived_category USING gin (name_en gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_derived_category_name_ja_trgm
    ON derived_category USING gin (name_ja gin_trgm_ops);
