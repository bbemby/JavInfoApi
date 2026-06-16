-- Exclude ebook titles from actress movie counts.
-- The discovery page filters out actresses with <= 1 movie, and ebooks should
-- not inflate that count, mirroring the catalog's `service_code <> 'ebook'` rule.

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
        SELECT va.actress_id, COUNT(*)::integer AS movie_count
        FROM derived_video_actress va
        JOIN derived_video v ON v.content_id = va.content_id
        WHERE v.service_code IS NULL OR v.service_code <> 'ebook'
        GROUP BY va.actress_id
    ) c ON c.actress_id = a.id;

    ANALYZE derived_actress_video_counts;
END;
$$;

SELECT refresh_derived_actress_video_counts();

ANALYZE derived_actress_video_counts;
