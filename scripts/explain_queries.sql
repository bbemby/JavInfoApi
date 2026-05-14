-- Representative performance probes for high-traffic API paths.
-- Run with scripts/explain_queries.sh against a populated local database.

\echo 'videos list default order'
EXPLAIN (FORMAT TEXT)
SELECT content_id, dvd_id, title_en, title_ja, runtime_mins, release_date,
       jacket_thumb_url, site_id, service_code
FROM derived_video
ORDER BY release_date DESC NULLS LAST, content_id DESC
LIMIT 21 OFFSET 0;

\echo 'dvd lookup normalized'
EXPLAIN (FORMAT TEXT)
SELECT content_id
FROM derived_video
WHERE lower(replace(replace(replace(dvd_id, '-', ''), '_', ''), ' ', '')) = lower(replace(replace(replace('ABC-123', '-', ''), '_', ''), ' ', ''))
LIMIT 20;

\echo 'actress filter'
EXPLAIN (FORMAT TEXT)
SELECT v.content_id, v.dvd_id, v.title_en, v.title_ja, v.runtime_mins, v.release_date,
       v.jacket_thumb_url, v.site_id, v.service_code
FROM derived_video v
WHERE EXISTS (
    SELECT 1
    FROM derived_video_actress va
    WHERE va.content_id = v.content_id
      AND va.actress_id = 1
)
ORDER BY v.release_date DESC NULLS LAST, v.content_id DESC
LIMIT 21 OFFSET 0;

\echo 'category filter'
EXPLAIN (FORMAT TEXT)
SELECT v.content_id, v.dvd_id, v.title_en, v.title_ja, v.runtime_mins, v.release_date,
       v.jacket_thumb_url, v.site_id, v.service_code
FROM derived_video v
WHERE EXISTS (
    SELECT 1
    FROM derived_video_category vc
    WHERE vc.content_id = v.content_id
      AND vc.category_id = 4025
)
ORDER BY v.release_date DESC NULLS LAST, v.content_id DESC
LIMIT 21 OFFSET 0;

\echo 'supplement movie list'
EXPLAIN (FORMAT TEXT)
SELECT DISTINCT ON (sm.id)
       sm.id, sm.canonical_number, sm.title, sm.release_date, sm.matched_content_id,
       COALESCE(sm.match_status, sm.status) AS status, sm.confidence, sm.created_at,
       COALESCE(candidates.match_candidate_count, 0) AS match_candidate_count
FROM supplement_movies sm
LEFT JOIN (
    SELECT supplement_movie_id, COUNT(*) FILTER (WHERE status <> 'rejected') AS match_candidate_count
    FROM supplement_movie_match_candidates
    GROUP BY supplement_movie_id
) candidates ON candidates.supplement_movie_id = sm.id
ORDER BY sm.id, sm.created_at DESC
LIMIT 21 OFFSET 0;
