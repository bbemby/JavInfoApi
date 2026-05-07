package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type supplementRepository struct {
	pool *pgxpool.Pool
}

func newSupplementRepository(pool *pgxpool.Pool) *supplementRepository {
	return &supplementRepository{pool: pool}
}

func (r *supplementRepository) GetActress(ctx context.Context, id int) (Actress, error) {
	var a Actress
	err := r.pool.QueryRow(ctx, `
		SELECT id, name_romaji, name_kanji, name_kana, image_url
		FROM derived_actress
		WHERE id = $1
	`, id).Scan(&a.ID, &a.NameRomaji, &a.NameKanji, &a.NameKana, &a.ImageURL)
	return a, err
}

func (r *supplementRepository) UpsertSourceFilmographyItem(ctx context.Context, item FilmographyItem) (bool, error) {
	var inserted bool
	err := r.pool.QueryRow(ctx, `
		INSERT INTO source_filmography_items (
			source, local_actress_id, source_actor_id, source_actor_name,
			source_movie_id, source_url, raw_number, normalized_number,
			title, release_date, actor_names, raw_data, fetched_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,NOW())
		ON CONFLICT (source, source_actor_id, source_movie_id) DO UPDATE SET
			local_actress_id = EXCLUDED.local_actress_id,
			source_actor_name = EXCLUDED.source_actor_name,
			source_url = EXCLUDED.source_url,
			raw_number = EXCLUDED.raw_number,
			normalized_number = EXCLUDED.normalized_number,
			title = EXCLUDED.title,
			release_date = EXCLUDED.release_date,
			actor_names = EXCLUDED.actor_names,
			raw_data = EXCLUDED.raw_data,
			fetched_at = NOW()
		RETURNING xmax = 0
	`, item.Source, item.LocalActressID, item.SourceActorID, item.SourceActorName,
		item.SourceMovieID, item.SourceURL, item.RawNumber, item.NormalizedNumber,
		item.Title, item.ReleaseDate, item.ActorNames, item.RawData).Scan(&inserted)
	return inserted, err
}

func (r *supplementRepository) ResolveFilmographyItem(ctx context.Context, item FilmographyItem) (ResolveOutcome, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ResolveOutcome{}, err
	}
	defer tx.Rollback(ctx)

	matchedContentID, err := findR18ContentID(ctx, tx, item.NormalizedNumber)
	if err != nil {
		return ResolveOutcome{}, err
	}

	var supplementID int64
	created := false
	status := "candidate"
	confidence := 0.700
	if matchedContentID != "" {
		status = "matched_r18"
		confidence = 0.950
	}

	if item.NormalizedNumber != "" {
		err = tx.QueryRow(ctx, `
			INSERT INTO supplement_movies (canonical_number, title, release_date, cover_url, matched_content_id, status, confidence, updated_at)
			VALUES ($1,$2,$3,NULL,$4,$5,$6,NOW())
			ON CONFLICT (canonical_number) WHERE canonical_number IS NOT NULL DO UPDATE SET
				title = COALESCE(supplement_movies.title, EXCLUDED.title),
				release_date = COALESCE(supplement_movies.release_date, EXCLUDED.release_date),
				matched_content_id = COALESCE(supplement_movies.matched_content_id, EXCLUDED.matched_content_id),
				status = CASE WHEN EXCLUDED.matched_content_id IS NOT NULL THEN 'matched_r18' ELSE supplement_movies.status END,
				confidence = GREATEST(supplement_movies.confidence, EXCLUDED.confidence),
				updated_at = NOW()
			RETURNING id, xmax = 0
		`, item.NormalizedNumber, nullEmpty(item.Title), item.ReleaseDate, nullEmpty(matchedContentID), status, confidence).Scan(&supplementID, &created)
	} else {
		err = tx.QueryRow(ctx, `
			INSERT INTO supplement_movies (canonical_number, title, release_date, matched_content_id, status, confidence, updated_at)
			VALUES (NULL,$1,$2,$3,$4,$5,NOW())
			RETURNING id, true
		`, nullEmpty(item.Title), item.ReleaseDate, nullEmpty(matchedContentID), status, confidence).Scan(&supplementID, &created)
	}
	if err != nil {
		return ResolveOutcome{}, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO supplement_movie_identities (
			supplement_movie_id, source, source_movie_id, source_url,
			raw_number, normalized_number, confidence
		) VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (source, source_movie_id) DO UPDATE SET
			supplement_movie_id = EXCLUDED.supplement_movie_id,
			source_url = EXCLUDED.source_url,
			raw_number = EXCLUDED.raw_number,
			normalized_number = EXCLUDED.normalized_number,
			confidence = GREATEST(supplement_movie_identities.confidence, EXCLUDED.confidence)
	`, supplementID, item.Source, item.SourceMovieID, nullEmpty(item.SourceURL), nullEmpty(item.RawNumber), nullEmpty(item.NormalizedNumber), confidence)
	if err != nil {
		return ResolveOutcome{}, err
	}

	actressName := item.SourceActorName
	if actressName == "" && len(item.ActorNames) > 0 {
		actressName = item.ActorNames[0]
	}
	if actressName != "" {
		_, err = tx.Exec(ctx, `
			INSERT INTO supplement_movie_actresses (
				supplement_movie_id, local_actress_id, source, source_actor_id, actress_name, ordinality
			) VALUES ($1,$2,$3,$4,$5,1)
			ON CONFLICT (supplement_movie_id, source, actor_identity_key) DO UPDATE SET
				local_actress_id = COALESCE(supplement_movie_actresses.local_actress_id, EXCLUDED.local_actress_id),
				actress_name = EXCLUDED.actress_name,
				ordinality = COALESCE(supplement_movie_actresses.ordinality, EXCLUDED.ordinality)
		`, supplementID, item.LocalActressID, item.Source, nullEmpty(item.SourceActorID), actressName)
		if err != nil {
			return ResolveOutcome{}, err
		}
	}

	if err := upsertSupplementFieldValues(ctx, tx, supplementID, item, confidence); err != nil {
		return ResolveOutcome{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ResolveOutcome{}, err
	}
	return ResolveOutcome{SupplementMovieID: supplementID, CreatedSupplement: created, MatchedContentID: matchedContentID}, nil
}

func upsertSupplementFieldValues(ctx context.Context, tx pgx.Tx, supplementID int64, item FilmographyItem, confidence float64) error {
	fields := map[string]string{
		"title":             item.Title,
		"raw_number":        item.RawNumber,
		"normalized_number": item.NormalizedNumber,
		"source_url":        item.SourceURL,
	}
	if item.ReleaseDate != nil {
		fields["release_date"] = item.ReleaseDate.Format("2006-01-02")
	}
	for fieldName, fieldValue := range fields {
		if strings.TrimSpace(fieldValue) == "" {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO supplement_movie_field_values (supplement_movie_id, field_name, field_value, source, confidence, fetched_at)
			VALUES ($1,$2,$3,$4,$5,NOW())
			ON CONFLICT (supplement_movie_id, field_name, source) DO UPDATE SET
				field_value = EXCLUDED.field_value,
				confidence = GREATEST(supplement_movie_field_values.confidence, EXCLUDED.confidence),
				fetched_at = NOW()
		`, supplementID, fieldName, fieldValue, item.Source, confidence); err != nil {
			return err
		}
	}
	return nil
}

func findR18ContentID(ctx context.Context, tx pgx.Tx, normalizedNumber string) (string, error) {
	if normalizedNumber == "" {
		return "", nil
	}
	var contentID string
	err := tx.QueryRow(ctx, `
		SELECT content_id
		FROM derived_video
		WHERE regexp_replace(upper(COALESCE(dvd_id, '')), '[-_[:space:]]', '', 'g') = $1
		   OR upper(content_id) = $1
		ORDER BY release_date DESC NULLS LAST, content_id DESC
		LIMIT 1
	`, normalizedNumber).Scan(&contentID)
	if err == pgx.ErrNoRows {
		return "", nil
	}
	return contentID, err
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

	_, err = tx.Exec(ctx, `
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
			sm.canonical_number,
			NULL,
			sm.title,
			NULL,
			sm.release_date,
			sm.cover_url,
			sm.cover_url,
			NULL,
			'supplement',
			'supplement',
			(CASE WHEN sm.title IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN sm.release_date IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN sm.cover_url IS NOT NULL THEN 1 ELSE 0 END),
			NOW()
		FROM supplement_movies sm
		WHERE EXISTS (
			SELECT 1
			FROM supplement_movie_actresses sma
			WHERE sma.supplement_movie_id = sm.id
			  AND sma.local_actress_id = $1
		)
		  AND sm.matched_content_id IS NULL
		ON CONFLICT (resolved_id) DO UPDATE SET
			supplement_movie_id = EXCLUDED.supplement_movie_id,
			canonical_number = EXCLUDED.canonical_number,
			dvd_id = EXCLUDED.dvd_id,
			title_ja = EXCLUDED.title_ja,
			release_date = EXCLUDED.release_date,
			jacket_thumb_url = EXCLUDED.jacket_thumb_url,
			jacket_full_url = EXCLUDED.jacket_full_url,
			service_code = EXCLUDED.service_code,
			data_origin = EXCLUDED.data_origin,
			completeness_score = EXCLUDED.completeness_score,
			updated_at = NOW()
	`, actressID)
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(ctx, `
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
		FROM supplement_movies sm
		JOIN derived_video v ON v.content_id = sm.matched_content_id
		WHERE EXISTS (
			SELECT 1
			FROM supplement_movie_actresses sma
			WHERE sma.supplement_movie_id = sm.id
			  AND sma.local_actress_id = $1
		)
		  AND sm.matched_content_id IS NOT NULL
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
	`, actressID)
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
		whereClause += fmt.Sprintf(" AND EXTRACT(YEAR FROM rv.release_date) = $%d", argIndex)
		args = append(args, q.Year)
		argIndex++
	}

	var totalCount int
	countQuery := `
		SELECT COUNT(DISTINCT rv.resolved_id)
		FROM resolved_video_actresses rva
		JOIN resolved_videos rv ON rv.resolved_id = rva.resolved_id
	` + whereClause
	if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&totalCount); err != nil {
		return nil, 0, err
	}

	orderClause := parseResolvedSortClause(q.SortBy)
	offset := (q.Page - 1) * q.PageSize
	args = append(args, q.PageSize, offset)
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
		SELECT rv.resolved_id, rv.primary_content_id, rv.dvd_id, rv.canonical_number,
		       rv.title_en, rv.title_ja, rv.runtime_mins, rv.release_date,
		       rv.jacket_thumb_url, rv.service_code, rv.data_origin
		FROM (
			SELECT DISTINCT rv.resolved_id, rv.primary_content_id, rv.dvd_id, rv.canonical_number,
			       rv.title_en, rv.title_ja, rv.runtime_mins, rv.release_date,
			       rv.jacket_thumb_url, rv.service_code, rv.data_origin
			FROM resolved_video_actresses rva
			JOIN resolved_videos rv ON rv.resolved_id = rva.resolved_id
			%s
		) rv
		%s
		LIMIT $%d OFFSET $%d
	`, whereClause, orderClause, argIndex, argIndex+1), args...)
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

func scanResolvedVideoRow(row pgx.Row) (Video, error) {
	var v Video
	var resolvedID string
	var primaryContentID *string
	var releaseDate interface{}
	var serviceCode *string
	err := row.Scan(
		&resolvedID, &primaryContentID, &v.DvdID, &v.CanonicalNumber,
		&v.TitleEn, &v.TitleJa, &v.RuntimeMins, &releaseDate,
		&v.JacketThumbURL, &serviceCode, &v.DataOrigin,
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

func parseResolvedSortClause(sortBy string) string {
	if sortBy == "" {
		return "ORDER BY rv.release_date DESC NULLS LAST, rv.resolved_id DESC"
	}
	allowed := map[string]string{
		"release_date": "rv.release_date",
		"content_id":   "rv.resolved_id",
		"dvd_id":       "rv.dvd_id",
		"title_en":     "rv.title_en",
		"title_ja":     "rv.title_ja",
		"runtime_mins": "rv.runtime_mins",
	}
	var clauses []string
	for _, part := range strings.Split(sortBy, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		field := part
		dir := "ASC"
		if idx := strings.LastIndex(part, ":"); idx > 0 {
			field = part[:idx]
			if strings.ToLower(part[idx+1:]) == "desc" {
				dir = "DESC"
			}
		}
		column, ok := allowed[field]
		if !ok {
			continue
		}
		clause := column + " " + dir
		if field == "release_date" || field == "runtime_mins" {
			clause += " NULLS LAST"
		}
		clauses = append(clauses, clause)
	}
	if len(clauses) == 0 {
		return "ORDER BY rv.release_date DESC NULLS LAST, rv.resolved_id DESC"
	}
	return "ORDER BY " + strings.Join(clauses, ", ")
}

func nullEmpty(v string) interface{} {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}
