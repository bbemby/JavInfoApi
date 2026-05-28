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

\echo 'dvd fallback ilike'
EXPLAIN (FORMAT TEXT)
SELECT content_id, dvd_id, title_en, title_ja, runtime_mins, release_date,
       jacket_thumb_url, site_id, service_code
FROM derived_video
WHERE dvd_id ILIKE '%ABC-123%'
ORDER BY release_date DESC NULLS LAST, content_id DESC
LIMIT 21 OFFSET 0;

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

\echo 'video detail related joins'
EXPLAIN (FORMAT TEXT)
WITH target_video AS (
    SELECT content_id, maker_id, label_id, series_id
    FROM derived_video
    ORDER BY release_date DESC NULLS LAST, content_id DESC
    LIMIT 1
)
SELECT 'maker' AS relation, m.id::text AS related_id, m.name_en AS name
FROM target_video tv
JOIN derived_maker m ON m.id = tv.maker_id
UNION ALL
SELECT 'label' AS relation, l.id::text AS related_id, l.name_en AS name
FROM target_video tv
JOIN derived_label l ON l.id = tv.label_id
UNION ALL
SELECT 'series' AS relation, s.id::text AS related_id, s.name_en AS name
FROM target_video tv
JOIN derived_series s ON s.id = tv.series_id
UNION ALL
SELECT 'actress' AS relation, a.id::text AS related_id, a.name_romaji AS name
FROM target_video tv
JOIN derived_video_actress va ON va.content_id = tv.content_id
JOIN derived_actress a ON a.id = va.actress_id
UNION ALL
SELECT 'category' AS relation, c.id::text AS related_id, c.name_en AS name
FROM target_video tv
JOIN derived_video_category vc ON vc.content_id = tv.content_id
JOIN derived_category c ON c.id = vc.category_id
UNION ALL
SELECT 'director' AS relation, d.id::text AS related_id, d.name_romaji AS name
FROM target_video tv
JOIN derived_video_director vd ON vd.content_id = tv.content_id
JOIN derived_director d ON d.id = vd.director_id
UNION ALL
SELECT 'actor' AS relation, a.id::text AS related_id, a.name_kanji AS name
FROM target_video tv
JOIN derived_video_actor va ON va.content_id = tv.content_id
JOIN derived_actor a ON a.id = va.actor_id
UNION ALL
SELECT 'author' AS relation, a.id::text AS related_id, a.name_kanji AS name
FROM target_video tv
JOIN derived_video_author va ON va.content_id = tv.content_id
JOIN derived_author a ON a.id = va.author_id;

\echo 'actress videos include_total=0'
EXPLAIN (FORMAT TEXT)
SELECT v.content_id, v.dvd_id, v.title_en, v.title_ja, v.runtime_mins, v.release_date,
       v.jacket_thumb_url, v.site_id, v.service_code
FROM derived_video v
JOIN derived_video_actress va ON v.content_id = va.content_id
WHERE va.actress_id = 1
ORDER BY v.release_date DESC NULLS LAST, v.content_id DESC
LIMIT 20 OFFSET 0;

\echo 'labels list include_total=0'
EXPLAIN (FORMAT TEXT)
SELECT id, name_en, name_ja
FROM derived_label
WHERE 1=1
ORDER BY name_en
LIMIT 20 OFFSET 0;

\echo 'combined search actress category year'
EXPLAIN (FORMAT TEXT)
SELECT content_id, dvd_id, title_en, title_ja, runtime_mins, release_date,
       jacket_thumb_url, site_id, service_code
FROM derived_video
WHERE 1=1
  AND content_id IN (SELECT content_id FROM derived_video_actress WHERE actress_id = 1)
  AND content_id IN (SELECT content_id FROM derived_video_category WHERE category_id = 4025)
  AND release_date >= make_date(2020, 1, 1)
  AND release_date < make_date(2021, 1, 1)
ORDER BY release_date DESC NULLS LAST, content_id DESC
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

\echo 'supplement_movies missing_cover missing_runtime max_completeness'
EXPLAIN (FORMAT TEXT)
SELECT id, canonical_number, title, release_date, matched_content_id, status, confidence,
       number_family, match_status, match_reason, match_candidate_count,
       source, source_movie_id, source_url, local_actress_id, actress_name, updated_at
FROM (
    SELECT DISTINCT ON (sm.id)
           sm.id, sm.canonical_number, sm.title, sm.release_date, sm.matched_content_id,
           sm.status, sm.confidence, sm.number_family,
           CASE
               WHEN sm.matched_content_id IS NOT NULL THEN 'matched_r18'
               ELSE COALESCE(sm.match_status, sm.status)
           END AS match_status,
           sm.match_reason,
           COALESCE(candidate_counts.match_candidate_count, 0) AS match_candidate_count,
           smi.source, smi.source_movie_id, smi.source_url,
           sma.local_actress_id, sma.actress_name, sm.updated_at
    FROM supplement_movies sm
    LEFT JOIN supplement_movie_identities smi ON smi.supplement_movie_id = sm.id
    LEFT JOIN supplement_movie_actresses sma ON sma.supplement_movie_id = sm.id
    LEFT JOIN (
        SELECT supplement_movie_id, COUNT(*) FILTER (WHERE status <> 'rejected') AS match_candidate_count
        FROM supplement_movie_match_candidates
        GROUP BY supplement_movie_id
    ) candidate_counts ON candidate_counts.supplement_movie_id = sm.id
    WHERE 1=1
      AND sm.cover_url IS NULL
      AND NOT EXISTS (
          SELECT 1
          FROM supplement_movie_field_values f
          WHERE f.supplement_movie_id = sm.id
            AND f.field_name IN ('cover_url','cover_thumb_url')
            AND f.field_value <> ''
      )
      AND NOT EXISTS (
          SELECT 1
          FROM supplement_movie_field_values f
          WHERE f.supplement_movie_id = sm.id
            AND f.field_name = 'runtime_mins'
            AND f.field_value <> ''
      )
      AND EXISTS (
          SELECT 1
          FROM resolved_videos rv
          WHERE rv.supplement_movie_id = sm.id
            AND rv.completeness_score <= 60
      )
    ORDER BY sm.id, smi.source NULLS LAST, sma.local_actress_id NULLS LAST, sma.actress_name NULLS LAST
) movies
ORDER BY updated_at DESC, id DESC
LIMIT 20 OFFSET 0;
