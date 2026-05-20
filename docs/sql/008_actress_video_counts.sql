-- Precompute actress movie counts for fast /api/v1/actresses ranking.
-- Refresh this after imports so listActresses avoids per-row count subqueries.

CREATE TABLE IF NOT EXISTS derived_actress_video_counts (
    actress_id INTEGER PRIMARY KEY REFERENCES derived_actress(id) ON DELETE CASCADE,
    movie_count INTEGER NOT NULL DEFAULT 0,
    sort_name TEXT NOT NULL DEFAULT '',
    refreshed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE OR REPLACE FUNCTION refresh_derived_actress_video_counts()
RETURNS void
LANGUAGE plpgsql
AS $$
BEGIN
    TRUNCATE TABLE derived_actress_video_counts;

    INSERT INTO derived_actress_video_counts (actress_id, movie_count, sort_name, refreshed_at)
    SELECT
        a.id,
        COALESCE(c.movie_count, 0)::integer AS movie_count,
        lower(COALESCE(NULLIF(a.name_romaji, ''), NULLIF(a.name_kanji, ''), NULLIF(a.name_kana, ''), a.id::text)) AS sort_name,
        NOW() AS refreshed_at
    FROM derived_actress a
    LEFT JOIN (
        SELECT actress_id, COUNT(*)::integer AS movie_count
        FROM derived_video_actress
        GROUP BY actress_id
    ) c ON c.actress_id = a.id;

    ANALYZE derived_actress_video_counts;
END;
$$;

SELECT refresh_derived_actress_video_counts();

CREATE INDEX IF NOT EXISTS idx_derived_actress_video_counts_rank
    ON derived_actress_video_counts(movie_count DESC, sort_name ASC, actress_id ASC);

ANALYZE derived_actress_video_counts;
