-- Functional indexes for the supplement 番号 match candidate lookup
-- (findR18MatchCandidates in repository_supplement_detail.go).
--
-- That predicate applies
--     regexp_replace(upper(coalesce(dvd_id, '')), '[-_[:space:]]', '', 'g')
-- and upper(content_id) to EVERY row, which no plain index can serve, so the
-- lookup sequential-scanned all ~1.9M derived_video rows (~2.7s) for each movie
-- — the dominant cost of filmography resolve and "all"-source detail enrichment
-- (a prolific actress ran thousands of these back-to-back). These indexes match
-- the exact expressions, turning each match into a ~1ms bitmap index lookup.
--
-- Note: 002's idx_derived_video_dvd_id_normalized uses lower()+replace(...), a
-- different normalization, so it does NOT serve this predicate.
--
-- r18.dev derived_* table contents remain read-only; this migration only adds
-- indexes.

CREATE INDEX IF NOT EXISTS idx_derived_video_dvd_norm
    ON derived_video ((regexp_replace(upper(COALESCE(dvd_id, '')), '[-_[:space:]]', '', 'g')));

CREATE INDEX IF NOT EXISTS idx_derived_video_content_id_upper
    ON derived_video ((upper(content_id)));

ANALYZE derived_video;
