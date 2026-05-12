-- API performance indexes for high-frequency v1 read paths.
-- r18.dev derived_* table contents remain read-only; this migration only adds indexes.

CREATE INDEX IF NOT EXISTS idx_derived_video_release_content_desc
    ON derived_video(release_date DESC NULLS LAST, content_id DESC);

CREATE INDEX IF NOT EXISTS idx_derived_video_content_id
    ON derived_video(content_id);

CREATE INDEX IF NOT EXISTS idx_derived_video_dvd_id_normalized
    ON derived_video((lower(replace(replace(replace(dvd_id, '-', ''), '_', ''), ' ', ''))));

CREATE INDEX IF NOT EXISTS idx_derived_video_maker_id
    ON derived_video(maker_id);

CREATE INDEX IF NOT EXISTS idx_derived_video_label_id
    ON derived_video(label_id);

CREATE INDEX IF NOT EXISTS idx_derived_video_series_id
    ON derived_video(series_id);

CREATE INDEX IF NOT EXISTS idx_derived_video_site_id
    ON derived_video(site_id);

CREATE INDEX IF NOT EXISTS idx_derived_video_service_code
    ON derived_video(service_code);

CREATE INDEX IF NOT EXISTS idx_derived_video_runtime_mins
    ON derived_video(runtime_mins);

CREATE INDEX IF NOT EXISTS idx_derived_video_release_date
    ON derived_video(release_date);

CREATE INDEX IF NOT EXISTS idx_derived_video_actress_actress_content
    ON derived_video_actress(actress_id, content_id);

CREATE INDEX IF NOT EXISTS idx_derived_video_actress_content_ordinality
    ON derived_video_actress(content_id, ordinality);

CREATE INDEX IF NOT EXISTS idx_derived_video_category_category_content
    ON derived_video_category(category_id, content_id);

CREATE INDEX IF NOT EXISTS idx_derived_video_category_content
    ON derived_video_category(content_id);

CREATE INDEX IF NOT EXISTS idx_derived_video_director_content
    ON derived_video_director(content_id);

CREATE INDEX IF NOT EXISTS idx_derived_video_actor_content_ordinality
    ON derived_video_actor(content_id, ordinality);

CREATE INDEX IF NOT EXISTS idx_derived_video_author_content
    ON derived_video_author(content_id);

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_trgm') THEN
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_video_title_en_trgm ON derived_video USING gin (title_en gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_video_title_ja_trgm ON derived_video USING gin (title_ja gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_video_comment_en_trgm ON derived_video USING gin (comment_en gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_video_comment_ja_trgm ON derived_video USING gin (comment_ja gin_trgm_ops)';

        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_actress_name_romaji_trgm ON derived_actress USING gin (name_romaji gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_actress_name_kanji_trgm ON derived_actress USING gin (name_kanji gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_actress_name_kana_trgm ON derived_actress USING gin (name_kana gin_trgm_ops)';

        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_maker_name_en_trgm ON derived_maker USING gin (name_en gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_maker_name_ja_trgm ON derived_maker USING gin (name_ja gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_series_name_en_trgm ON derived_series USING gin (name_en gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_series_name_ja_trgm ON derived_series USING gin (name_ja gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_label_name_en_trgm ON derived_label USING gin (name_en gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_label_name_ja_trgm ON derived_label USING gin (name_ja gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_category_name_en_trgm ON derived_category USING gin (name_en gin_trgm_ops)';
        EXECUTE 'CREATE INDEX IF NOT EXISTS idx_derived_category_name_ja_trgm ON derived_category USING gin (name_ja gin_trgm_ops)';
    ELSE
        RAISE NOTICE 'pg_trgm is not installed; skipping trigram indexes. Run CREATE EXTENSION pg_trgm before this migration to enable fast ILIKE search indexes.';
    END IF;
END $$;
