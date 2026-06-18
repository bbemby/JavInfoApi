package main

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"time"
)

func (r *supplementRepository) RefreshResolvedMovie(ctx context.Context, supplementMovieID int64) (int, error) {
	result, err := r.pool.Exec(ctx, refreshResolvedMovieSQL(), supplementMovieID)
	if err != nil {
		return 0, err
	}
	return int(result.RowsAffected()), nil
}

func refreshResolvedMovieSQL() string {
	titleOrder := supplementFieldPriorityOrderSQL("title")
	releaseOrder := supplementFieldPriorityOrderSQL("release_date")
	runtimeOrder := supplementFieldPriorityOrderSQL("runtime_mins")
	coverOrder := supplementFieldPriorityOrderSQL("cover_url")
	coverThumbOrder := supplementFieldPriorityOrderSQL("cover_thumb_url")
	sampleOrder := supplementFieldPriorityOrderSQL("sample_movie_url")
	return fmt.Sprintf(`
		INSERT INTO resolved_videos (
			resolved_id, primary_content_id, supplement_movie_id, canonical_number, dvd_id,
			title_en, title_ja, runtime_mins, release_date,
			jacket_thumb_url, jacket_full_url, sample_url, service_code,
			data_origin, completeness_score, updated_at
		)
		SELECT
			CASE WHEN sm.matched_content_id IS NOT NULL THEN 'r18:' || v.content_id ELSE 'supp:' || sm.id::text END,
			CASE WHEN sm.matched_content_id IS NOT NULL THEN v.content_id ELSE NULL END,
			sm.id,
			COALESCE(regexp_replace(upper(COALESCE(v.dvd_id, v.content_id)), '[-_[:space:]]', '', 'g'), sm.canonical_number),
			COALESCE(v.dvd_id, CASE
				WHEN sm.canonical_number ~ '^FC2PPV[0-9]+$' THEN regexp_replace(sm.canonical_number, '^FC2PPV([0-9]+)$', 'FC2-PPV-\1')
				WHEN sm.canonical_number ~ '^[A-Z]+[0-9].*$' THEN regexp_replace(sm.canonical_number, '^([A-Z]+)([0-9].*)$', '\1-\2')
				ELSE sm.canonical_number
			END),
			v.title_en,
			COALESCE(v.title_ja, title_field.field_value, sm.title),
			COALESCE(v.runtime_mins, NULLIF(substring(runtime_field.field_value from '^[[:space:]]*([0-9]+)'), '')::integer),
			COALESCE(v.release_date, CASE WHEN release_field.field_value ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN substring(release_field.field_value from '^([0-9]{4}-[0-9]{2}-[0-9]{2})')::date ELSE NULL END, sm.release_date),
			COALESCE(v.jacket_thumb_url, cover_thumb_field.field_value, cover_field.field_value, sm.cover_url),
			COALESCE(v.jacket_full_url, cover_field.field_value, sm.cover_url),
			COALESCE(v.sample_url, sample_field.field_value),
			COALESCE(v.service_code, 'supplement'),
			CASE WHEN sm.matched_content_id IS NOT NULL THEN 'r18' ELSE 'supplement' END,
			(CASE WHEN COALESCE(v.title_ja, v.title_en, title_field.field_value, sm.title) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN COALESCE(v.release_date, CASE WHEN release_field.field_value ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN substring(release_field.field_value from '^([0-9]{4}-[0-9]{2}-[0-9]{2})')::date ELSE NULL END, sm.release_date) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN COALESCE(v.jacket_thumb_url, cover_thumb_field.field_value, cover_field.field_value, sm.cover_url) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN COALESCE(v.runtime_mins, NULLIF(substring(runtime_field.field_value from '^[[:space:]]*([0-9]+)'), '')::integer) IS NOT NULL THEN 1 ELSE 0 END),
			NOW()
		FROM supplement_movies sm
		LEFT JOIN derived_video v ON v.content_id = sm.matched_content_id
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'title'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) title_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'release_date'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) release_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'runtime_mins'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) runtime_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'cover_url'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) cover_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'cover_thumb_url'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) cover_thumb_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'sample_movie_url'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) sample_field ON true
		WHERE sm.id = $1
		  AND sm.status <> 'manual_ignored'
		  AND sm.match_status <> 'manual_ignored'
		  AND (sm.matched_content_id IS NULL OR v.content_id IS NOT NULL)
		ON CONFLICT (resolved_id) DO UPDATE SET
			primary_content_id = EXCLUDED.primary_content_id,
			supplement_movie_id = EXCLUDED.supplement_movie_id,
			canonical_number = EXCLUDED.canonical_number,
			dvd_id = EXCLUDED.dvd_id,
			title_en = EXCLUDED.title_en,
			title_ja = EXCLUDED.title_ja,
			runtime_mins = EXCLUDED.runtime_mins,
			release_date = EXCLUDED.release_date,
			jacket_thumb_url = EXCLUDED.jacket_thumb_url,
			jacket_full_url = EXCLUDED.jacket_full_url,
			sample_url = EXCLUDED.sample_url,
			service_code = EXCLUDED.service_code,
			data_origin = EXCLUDED.data_origin,
			completeness_score = EXCLUDED.completeness_score,
			updated_at = NOW()
	`, titleOrder, releaseOrder, runtimeOrder, coverOrder, coverThumbOrder, sampleOrder)
}

func (r *supplementRepository) RefreshResolvedActress(ctx context.Context, actressID int) (int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM resolved_video_actresses WHERE local_actress_id = $1`, actressID); err != nil {
		return 0, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO resolved_videos (
			resolved_id, primary_content_id, supplement_movie_id, canonical_number, dvd_id,
			title_en, title_ja, runtime_mins, release_date,
			jacket_thumb_url, jacket_full_url, sample_url, service_code,
			data_origin, completeness_score, updated_at
		)
		SELECT
			'r18:' || v.content_id,
			v.content_id,
			NULL,
			regexp_replace(upper(COALESCE(v.dvd_id, v.content_id)), '[-_[:space:]]', '', 'g'),
			v.dvd_id,
			v.title_en,
			v.title_ja,
			v.runtime_mins,
			v.release_date,
			v.jacket_thumb_url,
			v.jacket_full_url,
			v.sample_url,
			v.service_code,
			'r18',
			(CASE WHEN v.title_ja IS NOT NULL OR v.title_en IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN v.release_date IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN v.jacket_thumb_url IS NOT NULL THEN 1 ELSE 0 END),
			NOW()
		FROM derived_video v
		JOIN derived_video_actress va ON va.content_id = v.content_id
		WHERE va.actress_id = $1
		ON CONFLICT (resolved_id) DO UPDATE SET
			primary_content_id = EXCLUDED.primary_content_id,
			canonical_number = EXCLUDED.canonical_number,
			dvd_id = EXCLUDED.dvd_id,
			title_en = EXCLUDED.title_en,
			title_ja = EXCLUDED.title_ja,
			runtime_mins = EXCLUDED.runtime_mins,
			release_date = EXCLUDED.release_date,
			jacket_thumb_url = EXCLUDED.jacket_thumb_url,
			jacket_full_url = EXCLUDED.jacket_full_url,
			sample_url = EXCLUDED.sample_url,
			service_code = EXCLUDED.service_code,
			data_origin = EXCLUDED.data_origin,
			completeness_score = EXCLUDED.completeness_score,
			updated_at = NOW()
	`, actressID)
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO resolved_video_actresses (resolved_id, local_actress_id, actress_name, ordinality, source)
		SELECT
			'r18:' || va.content_id,
			va.actress_id,
			COALESCE(a.name_kanji, a.name_romaji, a.name_kana, 'unknown'),
			va.ordinality,
			'r18dev'
		FROM derived_video_actress va
		JOIN derived_actress a ON a.id = va.actress_id
		WHERE va.actress_id = $1
		ON CONFLICT (resolved_id, source, actress_name) DO UPDATE SET
			local_actress_id = EXCLUDED.local_actress_id,
			ordinality = EXCLUDED.ordinality
	`, actressID)
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(ctx, supplementOnlyResolvedActressSQL(), actressID)
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(ctx, matchedR18ResolvedActressSQL(), actressID)
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO resolved_video_actresses (resolved_id, local_actress_id, actress_name, ordinality, source)
		SELECT DISTINCT ON (sm.matched_content_id, sma.source, sma.actress_name)
			'r18:' || sm.matched_content_id,
			sma.local_actress_id,
			sma.actress_name,
			sma.ordinality,
			sma.source
		FROM supplement_movies sm
		JOIN supplement_movie_actresses sma ON sma.supplement_movie_id = sm.id
		WHERE sma.local_actress_id = $1
		  AND sm.matched_content_id IS NOT NULL
		ORDER BY sm.matched_content_id, sma.source, sma.actress_name, sma.ordinality NULLS LAST
		ON CONFLICT (resolved_id, source, actress_name) DO UPDATE SET
			local_actress_id = EXCLUDED.local_actress_id,
			ordinality = EXCLUDED.ordinality
	`, actressID)
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO resolved_video_actresses (resolved_id, local_actress_id, actress_name, ordinality, source)
		SELECT DISTINCT ON (sm.id, sma.source, sma.actress_name)
			'supp:' || sm.id::text,
			sma.local_actress_id,
			sma.actress_name,
			sma.ordinality,
			sma.source
		FROM supplement_movies sm
		JOIN supplement_movie_actresses sma ON sma.supplement_movie_id = sm.id
		WHERE sma.local_actress_id = $1
		  AND sm.matched_content_id IS NULL
		ORDER BY sm.id, sma.source, sma.actress_name, sma.ordinality NULLS LAST
		ON CONFLICT (resolved_id, source, actress_name) DO UPDATE SET
			local_actress_id = EXCLUDED.local_actress_id,
			ordinality = EXCLUDED.ordinality
	`, actressID)
	if err != nil {
		return 0, err
	}

	var refreshed int
	if err := tx.QueryRow(ctx, `SELECT COUNT(DISTINCT resolved_id) FROM resolved_video_actresses WHERE local_actress_id = $1`, actressID).Scan(&refreshed); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return refreshed, nil
}

func supplementOnlyResolvedActressSQL() string {
	titleOrder := supplementFieldPriorityOrderSQL("title")
	releaseOrder := supplementFieldPriorityOrderSQL("release_date")
	runtimeOrder := supplementFieldPriorityOrderSQL("runtime_mins")
	coverOrder := supplementFieldPriorityOrderSQL("cover_url")
	coverThumbOrder := supplementFieldPriorityOrderSQL("cover_thumb_url")
	sampleOrder := supplementFieldPriorityOrderSQL("sample_movie_url")
	return fmt.Sprintf(`
		INSERT INTO resolved_videos (
			resolved_id, primary_content_id, supplement_movie_id, canonical_number, dvd_id,
			title_en, title_ja, runtime_mins, release_date,
			jacket_thumb_url, jacket_full_url, sample_url, service_code,
			data_origin, completeness_score, updated_at
		)
		SELECT
			'supp:' || sm.id::text,
			NULL,
			sm.id,
			sm.canonical_number,
			CASE
				WHEN sm.canonical_number ~ '^FC2PPV[0-9]+$' THEN regexp_replace(sm.canonical_number, '^FC2PPV([0-9]+)$', 'FC2-PPV-\1')
				WHEN sm.canonical_number ~ '^[A-Z]+[0-9].*$' THEN regexp_replace(sm.canonical_number, '^([A-Z]+)([0-9].*)$', '\1-\2')
				ELSE sm.canonical_number
			END,
			NULL,
			COALESCE(title_field.field_value, sm.title),
			NULLIF(substring(runtime_field.field_value from '^[[:space:]]*([0-9]+)'), '')::integer,
			COALESCE(CASE WHEN release_field.field_value ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN substring(release_field.field_value from '^([0-9]{4}-[0-9]{2}-[0-9]{2})')::date ELSE NULL END, sm.release_date),
			COALESCE(cover_thumb_field.field_value, cover_field.field_value, sm.cover_url),
			COALESCE(cover_field.field_value, sm.cover_url),
			sample_field.field_value,
			'supplement',
			'supplement',
			(CASE WHEN COALESCE(title_field.field_value, sm.title) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN COALESCE(CASE WHEN release_field.field_value ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN substring(release_field.field_value from '^([0-9]{4}-[0-9]{2}-[0-9]{2})')::date ELSE NULL END, sm.release_date) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN COALESCE(cover_field.field_value, sm.cover_url) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN runtime_field.field_value IS NOT NULL THEN 1 ELSE 0 END),
			NOW()
		FROM supplement_movies sm
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'title'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) title_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'release_date'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) release_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'runtime_mins'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) runtime_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'cover_url'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) cover_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'cover_thumb_url'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) cover_thumb_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'sample_movie_url'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) sample_field ON true
		WHERE EXISTS (
			SELECT 1
			FROM supplement_movie_actresses sma
			WHERE sma.supplement_movie_id = sm.id
			  AND sma.local_actress_id = $1
		)
		  AND sm.matched_content_id IS NULL
		  AND sm.status <> 'manual_ignored'
		  AND sm.match_status <> 'manual_ignored'
		ON CONFLICT (resolved_id) DO UPDATE SET
			supplement_movie_id = EXCLUDED.supplement_movie_id,
			canonical_number = EXCLUDED.canonical_number,
			dvd_id = EXCLUDED.dvd_id,
			title_ja = EXCLUDED.title_ja,
			runtime_mins = EXCLUDED.runtime_mins,
			release_date = EXCLUDED.release_date,
			jacket_thumb_url = EXCLUDED.jacket_thumb_url,
			jacket_full_url = EXCLUDED.jacket_full_url,
			sample_url = EXCLUDED.sample_url,
			service_code = EXCLUDED.service_code,
			data_origin = EXCLUDED.data_origin,
			completeness_score = EXCLUDED.completeness_score,
			updated_at = NOW()
	`, titleOrder, releaseOrder, runtimeOrder, coverOrder, coverThumbOrder, sampleOrder)
}

func matchedR18ResolvedActressSQL() string {
	titleOrder := supplementFieldPriorityOrderSQL("title")
	releaseOrder := supplementFieldPriorityOrderSQL("release_date")
	runtimeOrder := supplementFieldPriorityOrderSQL("runtime_mins")
	coverOrder := supplementFieldPriorityOrderSQL("cover_url")
	coverThumbOrder := supplementFieldPriorityOrderSQL("cover_thumb_url")
	sampleOrder := supplementFieldPriorityOrderSQL("sample_movie_url")
	return fmt.Sprintf(`
		INSERT INTO resolved_videos (
			resolved_id, primary_content_id, supplement_movie_id, canonical_number, dvd_id,
			title_en, title_ja, runtime_mins, release_date,
			jacket_thumb_url, jacket_full_url, sample_url, service_code,
			data_origin, completeness_score, updated_at
		)
		SELECT DISTINCT ON (v.content_id)
			'r18:' || v.content_id,
			v.content_id,
			sm.id,
			regexp_replace(upper(COALESCE(v.dvd_id, v.content_id)), '[-_[:space:]]', '', 'g'),
			COALESCE(v.dvd_id, CASE
				WHEN sm.canonical_number ~ '^FC2PPV[0-9]+$' THEN regexp_replace(sm.canonical_number, '^FC2PPV([0-9]+)$', 'FC2-PPV-\1')
				WHEN sm.canonical_number ~ '^[A-Z]+[0-9].*$' THEN regexp_replace(sm.canonical_number, '^([A-Z]+)([0-9].*)$', '\1-\2')
				ELSE sm.canonical_number
			END),
			v.title_en,
			COALESCE(v.title_ja, title_field.field_value, sm.title),
			COALESCE(v.runtime_mins, NULLIF(substring(runtime_field.field_value from '^[[:space:]]*([0-9]+)'), '')::integer),
			COALESCE(v.release_date, CASE WHEN release_field.field_value ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN substring(release_field.field_value from '^([0-9]{4}-[0-9]{2}-[0-9]{2})')::date ELSE NULL END, sm.release_date),
			COALESCE(v.jacket_thumb_url, cover_thumb_field.field_value, cover_field.field_value, sm.cover_url),
			COALESCE(v.jacket_full_url, cover_field.field_value, sm.cover_url),
			COALESCE(v.sample_url, sample_field.field_value),
			v.service_code,
			'r18',
			(CASE WHEN COALESCE(v.title_ja, v.title_en, title_field.field_value, sm.title) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN COALESCE(v.release_date, CASE WHEN release_field.field_value ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN substring(release_field.field_value from '^([0-9]{4}-[0-9]{2}-[0-9]{2})')::date ELSE NULL END, sm.release_date) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN COALESCE(v.jacket_thumb_url, cover_thumb_field.field_value, cover_field.field_value, sm.cover_url) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN COALESCE(v.runtime_mins, NULLIF(substring(runtime_field.field_value from '^[[:space:]]*([0-9]+)'), '')::integer) IS NOT NULL THEN 1 ELSE 0 END),
			NOW()
		FROM supplement_movies sm
		JOIN derived_video v ON v.content_id = sm.matched_content_id
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'title'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) title_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'release_date'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) release_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'runtime_mins'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) runtime_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'cover_url'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) cover_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'cover_thumb_url'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) cover_thumb_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'sample_movie_url'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) sample_field ON true
		WHERE EXISTS (
			SELECT 1
			FROM supplement_movie_actresses sma
			WHERE sma.supplement_movie_id = sm.id
			  AND sma.local_actress_id = $1
		)
		  AND sm.matched_content_id IS NOT NULL
		  AND sm.status <> 'manual_ignored'
		  AND sm.match_status <> 'manual_ignored'
		ORDER BY v.content_id, sm.id
		ON CONFLICT (resolved_id) DO UPDATE SET
			primary_content_id = EXCLUDED.primary_content_id,
			supplement_movie_id = COALESCE(resolved_videos.supplement_movie_id, EXCLUDED.supplement_movie_id),
			canonical_number = EXCLUDED.canonical_number,
			dvd_id = EXCLUDED.dvd_id,
			title_en = EXCLUDED.title_en,
			title_ja = EXCLUDED.title_ja,
			runtime_mins = EXCLUDED.runtime_mins,
			release_date = EXCLUDED.release_date,
			jacket_thumb_url = EXCLUDED.jacket_thumb_url,
			jacket_full_url = EXCLUDED.jacket_full_url,
			sample_url = EXCLUDED.sample_url,
			service_code = EXCLUDED.service_code,
			data_origin = EXCLUDED.data_origin,
			completeness_score = EXCLUDED.completeness_score,
			updated_at = NOW()
	`, titleOrder, releaseOrder, runtimeOrder, coverOrder, coverThumbOrder, sampleOrder)
}

func (r *supplementRepository) ListResolvedActressVideos(ctx context.Context, q ResolvedActressVideoQuery) ([]Video, int, error) {
	whereClause := "WHERE rva.local_actress_id = $1"
	args := []interface{}{q.ActressID}
	argIndex := 2

	if q.ServiceCode != "" {
		whereClause += fmt.Sprintf(" AND rv.service_code = $%d", argIndex)
		args = append(args, q.ServiceCode)
		argIndex++
	}
	if q.Year > 0 {
		argIndex = appendYearDateRange(&whereClause, &args, argIndex, "rv.release_date", q.Year, q.Year)
	}

	totalCount := -1
	if shouldCountResolvedActressVideosTotal(q.IncludeTotal) {
		countQuery := resolvedActressVideosCountSQL(whereClause, q.IncludeTotal)
		if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&totalCount); err != nil {
			return nil, 0, err
		}
	}

	orderClause := parseResolvedSortClause(q.SortBy)
	offset := (q.Page - 1) * q.PageSize
	args = append(args, q.PageSize, offset)
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
			SELECT rv.resolved_id, rv.primary_content_id, rv.dvd_id, rv.canonical_number,
			       rv.title_en, rv.title_ja, rv.runtime_mins, rv.release_date,
			       rv.jacket_thumb_url, rv.jacket_full_url,
			       summary_field.field_value AS summary,
			       score_field.field_value::double precision AS score,
			       COALESCE(summary_field.source, score_field.source) AS meta_provider,
			       rv.service_code, rv.data_origin
			FROM (
				SELECT DISTINCT rv.resolved_id, rv.primary_content_id, rv.supplement_movie_id, rv.dvd_id, rv.canonical_number,
				       rv.title_en, rv.title_ja, rv.runtime_mins, rv.release_date,
				       rv.jacket_thumb_url, rv.jacket_full_url, rv.service_code, rv.data_origin
				FROM resolved_video_actresses rva
				JOIN resolved_videos rv ON rv.resolved_id = rva.resolved_id
				%s
		) rv
		LEFT JOIN LATERAL (
			SELECT field_value, source FROM supplement_movie_field_values
			WHERE supplement_movie_id = rv.supplement_movie_id AND field_name = 'summary'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) summary_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value, source FROM supplement_movie_field_values
			WHERE supplement_movie_id = rv.supplement_movie_id AND field_name = 'score'
			ORDER BY %s DESC, confidence DESC, fetched_at DESC
			LIMIT 1
		) score_field ON true
		%s
		LIMIT $%d OFFSET $%d
	`, whereClause, supplementFieldPriorityOrderSQL("summary"), supplementFieldPriorityOrderSQL("score"), orderClause, argIndex, argIndex+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	videos := []Video{}
	for rows.Next() {
		v, err := scanResolvedVideoRow(rows)
		if err == nil {
			videos = append(videos, v)
		}
	}
	return videos, totalCount, rows.Err()
}

func shouldCountResolvedActressVideosTotal(includeTotal bool) bool {
	return includeTotal
}

func resolvedActressVideosCountSQL(whereClause string, includeTotal bool) string {
	if !shouldCountResolvedActressVideosTotal(includeTotal) {
		return ""
	}
	return `
		SELECT COUNT(DISTINCT rv.resolved_id)
		FROM resolved_video_actresses rva
		JOIN resolved_videos rv ON rv.resolved_id = rva.resolved_id
	` + whereClause
}

func scanResolvedVideoRow(row pgx.Row) (Video, error) {
	var v Video
	var resolvedID string
	var primaryContentID *string
	var releaseDate interface{}
	var serviceCode *string
	err := row.Scan(
		&resolvedID, &primaryContentID, &v.DvdID, &v.CanonicalNumber,
		&v.TitleEn, &v.TitleJa, &v.RuntimeMins, &releaseDate,
		&v.JacketThumbURL, &v.JacketFullURL, &v.Summary, &v.Score,
		&v.MetaProvider, &serviceCode, &v.DataOrigin,
	)
	if err != nil {
		return v, err
	}
	v.ResolvedID = resolvedID
	if primaryContentID != nil && *primaryContentID != "" {
		v.ContentID = *primaryContentID
	} else {
		v.ContentID = resolvedID
	}
	if serviceCode != nil {
		v.ServiceCode = *serviceCode
	}
	if releaseDate != nil {
		if td, ok := releaseDate.(time.Time); ok {
			s := td.Format("2006-01-02")
			v.ReleaseDate = &s
		}
	}
	return v, nil
}
