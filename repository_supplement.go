package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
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

func (r *supplementRepository) UpsertSourceMovieDetail(ctx context.Context, detail MovieDetail) error {
	fetchedAt := detail.FetchedAt
	if fetchedAt.IsZero() {
		fetchedAt = time.Now().UTC()
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO source_movie_details (
			source, source_movie_id, source_url, raw_number, normalized_number,
			title, release_date, runtime_mins, cover_url, maker_name, label_name,
			series_name, genres, actor_names, sample_image_urls, raw_data, fetched_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
		ON CONFLICT (source, source_movie_id) DO UPDATE SET
			source_url = EXCLUDED.source_url,
			raw_number = EXCLUDED.raw_number,
			normalized_number = EXCLUDED.normalized_number,
			title = EXCLUDED.title,
			release_date = EXCLUDED.release_date,
			runtime_mins = EXCLUDED.runtime_mins,
			cover_url = EXCLUDED.cover_url,
			maker_name = EXCLUDED.maker_name,
			label_name = EXCLUDED.label_name,
			series_name = EXCLUDED.series_name,
			genres = EXCLUDED.genres,
			actor_names = EXCLUDED.actor_names,
			sample_image_urls = EXCLUDED.sample_image_urls,
			raw_data = EXCLUDED.raw_data,
			fetched_at = EXCLUDED.fetched_at
	`, detail.Source, detail.SourceMovieID, nullEmpty(detail.SourceURL), nullEmpty(detail.RawNumber),
		nullEmpty(detail.NormalizedNumber), nullEmpty(detail.Title), detail.ReleaseDate, detail.RuntimeMins,
		nullEmpty(firstNonEmpty(detail.CoverURL, detail.CoverThumbURL)), nullEmpty(detail.MakerName),
		nullEmpty(detail.LabelName), nullEmpty(detail.SeriesName), detail.CategoryNames, detail.ActorNames,
		detail.SampleImageURLs, detail.RawData, fetchedAt)
	return err
}

func (r *supplementRepository) FindSupplementMovieForDetail(ctx context.Context, detail MovieDetail) (int64, error) {
	if detail.Source != "" && detail.SourceMovieID != "" {
		var supplementID int64
		err := r.pool.QueryRow(ctx, `
			SELECT supplement_movie_id
			FROM supplement_movie_identities
			WHERE source = $1 AND source_movie_id = $2
			LIMIT 1
		`, detail.Source, detail.SourceMovieID).Scan(&supplementID)
		if err == nil {
			return supplementID, nil
		}
		if err != pgx.ErrNoRows {
			return 0, err
		}
	}

	normalizedNumber := detail.NormalizedNumber
	if normalizedNumber == "" {
		normalizedNumber = normalizeMovieNumber(firstNonEmpty(detail.RawNumber, detail.DisplayNumber, detail.SourceMovieID))
	}
	if normalizedNumber == "" {
		return 0, fmt.Errorf("movie detail has no usable identity: source=%s source_movie_id=%s", detail.Source, detail.SourceMovieID)
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	matchedContentID, err := findR18ContentID(ctx, tx, normalizedNumber)
	if err != nil {
		return 0, err
	}
	status := "candidate"
	confidence := 0.750
	if matchedContentID != "" {
		status = "matched_r18"
		confidence = 0.950
	}

	var supplementID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO supplement_movies (canonical_number, title, release_date, cover_url, matched_content_id, status, confidence, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,NOW())
		ON CONFLICT (canonical_number) WHERE canonical_number IS NOT NULL DO UPDATE SET
			title = COALESCE(EXCLUDED.title, supplement_movies.title),
			release_date = COALESCE(EXCLUDED.release_date, supplement_movies.release_date),
			cover_url = COALESCE(EXCLUDED.cover_url, supplement_movies.cover_url),
			matched_content_id = COALESCE(supplement_movies.matched_content_id, EXCLUDED.matched_content_id),
			status = CASE WHEN EXCLUDED.matched_content_id IS NOT NULL THEN 'matched_r18' ELSE supplement_movies.status END,
			confidence = GREATEST(supplement_movies.confidence, EXCLUDED.confidence),
			updated_at = NOW()
		RETURNING id
	`, normalizedNumber, nullEmpty(detail.Title), detail.ReleaseDate, nullEmpty(firstNonEmpty(detail.CoverURL, detail.CoverThumbURL)),
		nullEmpty(matchedContentID), status, confidence).Scan(&supplementID)
	if err != nil {
		return 0, err
	}

	if detail.Source != "" && detail.SourceMovieID != "" {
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
		`, supplementID, detail.Source, detail.SourceMovieID, nullEmpty(detail.SourceURL),
			nullEmpty(detail.RawNumber), nullEmpty(normalizedNumber), confidence)
		if err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return supplementID, nil
}

func (r *supplementRepository) UpsertSupplementMovieFieldValues(ctx context.Context, supplementMovieID int64, detail MovieDetail) error {
	fields, err := movieDetailFieldValues(detail)
	if err != nil {
		return err
	}
	fetchedAt := detail.FetchedAt
	if fetchedAt.IsZero() {
		fetchedAt = time.Now().UTC()
	}
	for fieldName, fieldValue := range fields {
		if _, err := r.pool.Exec(ctx, `
			INSERT INTO supplement_movie_field_values (supplement_movie_id, field_name, field_value, source, confidence, fetched_at)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (supplement_movie_id, field_name, source) DO UPDATE SET
				field_value = EXCLUDED.field_value,
				confidence = GREATEST(supplement_movie_field_values.confidence, EXCLUDED.confidence),
				fetched_at = EXCLUDED.fetched_at
		`, supplementMovieID, fieldName, fieldValue, detail.Source, 0.850, fetchedAt); err != nil {
			return err
		}
	}
	return nil
}

func (r *supplementRepository) RefreshResolvedMovie(ctx context.Context, supplementMovieID int64) (int, error) {
	result, err := r.pool.Exec(ctx, `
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
			runtime_field.field_value::integer,
			COALESCE(release_field.field_value::date, sm.release_date),
			COALESCE(cover_thumb_field.field_value, cover_field.field_value, sm.cover_url),
			COALESCE(cover_field.field_value, sm.cover_url),
			sample_field.field_value,
			'supplement',
			'supplement',
			(CASE WHEN COALESCE(title_field.field_value, sm.title) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN COALESCE(release_field.field_value::date, sm.release_date) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN COALESCE(cover_field.field_value, sm.cover_url) IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN runtime_field.field_value IS NOT NULL THEN 1 ELSE 0 END),
			NOW()
		FROM supplement_movies sm
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'title'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) title_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'release_date'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) release_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'runtime_mins'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) runtime_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'cover_url'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) cover_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'cover_thumb_url'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) cover_thumb_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'sample_movie_url'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) sample_field ON true
		WHERE sm.id = $1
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
	`, supplementMovieID)
	if err != nil {
		return 0, err
	}
	return int(result.RowsAffected()), nil
}

func movieDetailFieldValues(detail MovieDetail) (map[string]string, error) {
	fields := map[string]string{
		"title":             detail.Title,
		"raw_number":        detail.RawNumber,
		"normalized_number": detail.NormalizedNumber,
		"display_number":    detail.DisplayNumber,
		"maker_name":        detail.MakerName,
		"label_name":        detail.LabelName,
		"series_name":       detail.SeriesName,
		"cover_url":         detail.CoverURL,
		"cover_thumb_url":   detail.CoverThumbURL,
		"sample_movie_url":  detail.SampleMovieURL,
		"source_url":        detail.SourceURL,
	}
	if detail.ReleaseDate != nil {
		fields["release_date"] = detail.ReleaseDate.Format("2006-01-02")
	}
	if detail.RuntimeMins != nil {
		fields["runtime_mins"] = strconv.Itoa(*detail.RuntimeMins)
	}
	jsonFields := map[string][]string{
		"category_names":    detail.CategoryNames,
		"actor_names":       detail.ActorNames,
		"sample_image_urls": detail.SampleImageURLs,
	}
	for fieldName, values := range jsonFields {
		if len(values) == 0 {
			continue
		}
		raw, err := json.Marshal(values)
		if err != nil {
			return nil, err
		}
		fields[fieldName] = string(raw)
	}
	for fieldName, fieldValue := range fields {
		if strings.TrimSpace(fieldValue) == "" {
			delete(fields, fieldName)
		}
	}
	return fields, nil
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
			CASE
				WHEN sm.canonical_number ~ '^FC2PPV[0-9]+$' THEN regexp_replace(sm.canonical_number, '^FC2PPV([0-9]+)$', 'FC2-PPV-\1')
				WHEN sm.canonical_number ~ '^[A-Z]+[0-9].*$' THEN regexp_replace(sm.canonical_number, '^([A-Z]+)([0-9].*)$', '\1-\2')
				ELSE sm.canonical_number
			END,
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

func (r *supplementRepository) CreateSupplementJob(ctx context.Context, source, jobType string, actressID int) (SupplementJob, bool, error) {
	if existing, err := r.GetActiveSupplementJob(ctx, source, jobType, actressID); err == nil {
		return existing, true, nil
	} else if err != pgx.ErrNoRows {
		return SupplementJob{}, false, err
	}

	job, err := scanSupplementJob(r.pool.QueryRow(ctx, `
		INSERT INTO source_fetch_jobs (source, job_type, local_actress_id, status, created_at)
		VALUES ($1,$2,$3,'queued',NOW())
		RETURNING id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, created_at
	`, source, jobType, actressID))
	if err != nil {
		if existing, existingErr := r.GetActiveSupplementJob(ctx, source, jobType, actressID); existingErr == nil {
			return existing, true, nil
		}
	}
	return job, false, err
}

func (r *supplementRepository) CreateSupplementMovieDetailJob(ctx context.Context, source, sourceMovieID string) (SupplementJob, bool, error) {
	if existing, err := r.GetActiveSupplementMovieDetailJob(ctx, source, sourceMovieID); err == nil {
		return existing, true, nil
	} else if err != pgx.ErrNoRows {
		return SupplementJob{}, false, err
	}

	job, err := scanSupplementJob(r.pool.QueryRow(ctx, `
		INSERT INTO source_fetch_jobs (source, job_type, source_movie_id, status, created_at)
		VALUES ($1,'movie_detail',$2,'queued',NOW())
		RETURNING id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, created_at
	`, source, sourceMovieID))
	if err != nil {
		if existing, existingErr := r.GetActiveSupplementMovieDetailJob(ctx, source, sourceMovieID); existingErr == nil {
			return existing, true, nil
		}
	}
	return job, false, err
}

func (r *supplementRepository) GetActiveSupplementJob(ctx context.Context, source, jobType string, actressID int) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, created_at
		FROM source_fetch_jobs
		WHERE source = $1 AND job_type = $2 AND local_actress_id = $3 AND status IN ('queued', 'running')
		ORDER BY created_at DESC, id DESC
		LIMIT 1
	`, source, jobType, actressID))
}

func (r *supplementRepository) GetActiveSupplementMovieDetailJob(ctx context.Context, source, sourceMovieID string) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, created_at
		FROM source_fetch_jobs
		WHERE source = $1 AND job_type = 'movie_detail' AND source_movie_id = $2 AND status IN ('queued', 'running')
		ORDER BY created_at DESC, id DESC
		LIMIT 1
	`, source, sourceMovieID))
}

func (r *supplementRepository) MarkSupplementJobRunning(ctx context.Context, jobID int64) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'running', started_at = COALESCE(started_at, NOW()), last_error = NULL
		WHERE id = $1
	`, jobID)
	return err
}

func (r *supplementRepository) MarkSupplementJobSucceeded(ctx context.Context, jobID int64, result *SupplementFilmographyResult) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'succeeded', finished_at = NOW(), source_actor_name = $2,
			total_found = $3, inserted_count = $4, updated_count = $5,
			supplement_created = $6, matched_r18 = $7, resolved_refreshed = $8, last_error = NULL
		WHERE id = $1
	`, jobID, result.ActressName, result.TotalFound, result.SourceInserted, result.SourceUpdated,
		result.SupplementCreated, result.MatchedR18, result.ResolvedRefreshed)
	return err
}

func (r *supplementRepository) MarkSupplementMovieDetailJobSucceeded(ctx context.Context, jobID int64, result *MovieDetailResult) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'succeeded', finished_at = NOW(), source_movie_id = $2,
			total_found = 1, inserted_count = 1, updated_count = 0,
			supplement_created = 0, matched_r18 = 0, resolved_refreshed = $3, last_error = NULL
		WHERE id = $1
	`, jobID, result.SourceMovieID, result.ResolvedRefreshed)
	return err
}

func (r *supplementRepository) MarkSupplementJobFailed(ctx context.Context, jobID int64, jobErr error) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'failed', finished_at = NOW(), last_error = $2
		WHERE id = $1
	`, jobID, truncateString(jobErr.Error(), 4000))
	return err
}

func (r *supplementRepository) MarkStaleActiveSupplementJobsFailed(ctx context.Context, olderThan time.Duration) (int, error) {
	result, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'failed', finished_at = NOW(), last_error = 'stale active supplement job recovered'
		WHERE status IN ('queued', 'running') AND created_at < NOW() - ($1 * INTERVAL '1 second')
	`, int64(olderThan.Seconds()))
	if err != nil {
		return 0, err
	}
	return int(result.RowsAffected()), nil
}

func (r *supplementRepository) MarkSupplementJobCanceled(ctx context.Context, jobID int64) error {
	result, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'failed', finished_at = NOW(), last_error = 'canceled by supplement admin'
		WHERE id = $1 AND status IN ('queued', 'running')
	`, jobID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (r *supplementRepository) GetSupplementJob(ctx context.Context, jobID int64) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, created_at
		FROM source_fetch_jobs
		WHERE id = $1
	`, jobID))
}

func (r *supplementRepository) ListSupplementJobs(ctx context.Context, q SupplementJobQuery) ([]SupplementJob, int, error) {
	whereClause := "WHERE 1=1"
	args := []interface{}{}
	argIndex := 1
	if q.Source != "" {
		whereClause += fmt.Sprintf(" AND source = $%d", argIndex)
		args = append(args, q.Source)
		argIndex++
	}
	if q.Status != "" {
		whereClause += fmt.Sprintf(" AND status = $%d", argIndex)
		args = append(args, q.Status)
		argIndex++
	}
	if q.LocalActressID > 0 {
		whereClause += fmt.Sprintf(" AND local_actress_id = $%d", argIndex)
		args = append(args, q.LocalActressID)
		argIndex++
	}

	var totalCount int
	if err := r.pool.QueryRow(ctx, "SELECT COUNT(*) FROM source_fetch_jobs "+whereClause, args...).Scan(&totalCount); err != nil {
		return nil, 0, err
	}

	offset := (q.Page - 1) * q.PageSize
	args = append(args, q.PageSize, offset)
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, created_at
		FROM source_fetch_jobs
		%s
		ORDER BY created_at DESC, id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argIndex, argIndex+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	jobs := []SupplementJob{}
	for rows.Next() {
		job, err := scanSupplementJob(rows)
		if err != nil {
			return nil, 0, err
		}
		jobs = append(jobs, job)
	}
	return jobs, totalCount, rows.Err()
}

func (r *supplementRepository) GetSupplementActressStatus(ctx context.Context, actressID int, source string) (SupplementActressStatus, error) {
	status := SupplementActressStatus{ActressID: actressID, Source: source}

	lastJob, err := scanSupplementJob(r.pool.QueryRow(ctx, `
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, created_at
		FROM source_fetch_jobs
		WHERE local_actress_id = $1 AND source = $2 AND job_type = 'actress_filmography'
		ORDER BY created_at DESC, id DESC
		LIMIT 1
	`, actressID, source))
	if err != nil && err != pgx.ErrNoRows {
		return status, err
	}
	if err == nil {
		status.LastJob = &lastJob
	}

	if err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*), MAX(fetched_at)
		FROM source_filmography_items
		WHERE local_actress_id = $1 AND source = $2
	`, actressID, source).Scan(&status.SourceItems, &status.LastFetchedAt); err != nil {
		return status, err
	}

	if err := r.pool.QueryRow(ctx, `
		SELECT
			COUNT(DISTINCT sm.id),
			COUNT(DISTINCT sm.id) FILTER (WHERE sm.matched_content_id IS NOT NULL),
			COUNT(DISTINCT sm.id) FILTER (WHERE sm.matched_content_id IS NULL)
		FROM supplement_movies sm
		JOIN supplement_movie_actresses sma ON sma.supplement_movie_id = sm.id
		WHERE sma.local_actress_id = $1 AND sma.source = $2
	`, actressID, source).Scan(&status.SupplementMovies, &status.MatchedR18, &status.SupplementOnly); err != nil {
		return status, err
	}

	if err := r.pool.QueryRow(ctx, `
		SELECT COUNT(DISTINCT resolved_id)
		FROM resolved_video_actresses
		WHERE local_actress_id = $1
	`, actressID).Scan(&status.ResolvedVideos); err != nil {
		return status, err
	}

	return status, nil
}

func (r *supplementRepository) ListSupplementMovies(ctx context.Context, q SupplementMovieQuery) ([]SupplementMovieSummary, int, error) {
	whereClause := "WHERE 1=1"
	args := []interface{}{}
	argIndex := 1
	if q.Matched != nil {
		if *q.Matched {
			whereClause += " AND sm.matched_content_id IS NOT NULL"
		} else {
			whereClause += " AND sm.matched_content_id IS NULL"
		}
	}
	if q.Source != "" {
		whereClause += fmt.Sprintf(" AND smi.source = $%d", argIndex)
		args = append(args, q.Source)
		argIndex++
	}
	if q.LocalActressID > 0 {
		whereClause += fmt.Sprintf(" AND sma.local_actress_id = $%d", argIndex)
		args = append(args, q.LocalActressID)
		argIndex++
	}
	if q.Q != "" {
		whereClause += fmt.Sprintf(" AND (sm.canonical_number ILIKE $%d OR sm.title ILIKE $%d OR sm.matched_content_id ILIKE $%d OR smi.source_movie_id ILIKE $%d)", argIndex, argIndex, argIndex, argIndex)
		args = append(args, "%"+q.Q+"%")
		argIndex++
	}
	if q.MissingCover != nil {
		if *q.MissingCover {
			whereClause += " AND sm.cover_url IS NULL AND NOT EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name IN ('cover_url','cover_thumb_url') AND f.field_value <> '')"
		} else {
			whereClause += " AND (sm.cover_url IS NOT NULL OR EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name IN ('cover_url','cover_thumb_url') AND f.field_value <> ''))"
		}
	}
	if q.MissingRuntime != nil {
		if *q.MissingRuntime {
			whereClause += " AND NOT EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'runtime_mins' AND f.field_value <> '')"
		} else {
			whereClause += " AND EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'runtime_mins' AND f.field_value <> '')"
		}
	}
	if q.MissingMaker != nil {
		if *q.MissingMaker {
			whereClause += " AND NOT EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'maker_name' AND f.field_value <> '')"
		} else {
			whereClause += " AND EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'maker_name' AND f.field_value <> '')"
		}
	}
	if q.MissingCategories != nil {
		if *q.MissingCategories {
			whereClause += " AND NOT EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'category_names' AND f.field_value <> '')"
		} else {
			whereClause += " AND EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'category_names' AND f.field_value <> '')"
		}
	}
	if q.MaxCompleteness >= 0 {
		whereClause += fmt.Sprintf(" AND EXISTS (SELECT 1 FROM resolved_videos rv WHERE rv.supplement_movie_id = sm.id AND rv.completeness_score <= $%d)", argIndex)
		args = append(args, q.MaxCompleteness)
		argIndex++
	}

	var totalCount int
	countQuery := `
		SELECT COUNT(DISTINCT sm.id)
		FROM supplement_movies sm
		LEFT JOIN supplement_movie_identities smi ON smi.supplement_movie_id = sm.id
		LEFT JOIN supplement_movie_actresses sma ON sma.supplement_movie_id = sm.id
	` + whereClause
	if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&totalCount); err != nil {
		return nil, 0, err
	}

	offset := (q.Page - 1) * q.PageSize
	args = append(args, q.PageSize, offset)
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, canonical_number, title, release_date, matched_content_id, status, confidence,
		       source, source_movie_id, source_url, local_actress_id, actress_name, updated_at
		FROM (
			SELECT DISTINCT ON (sm.id)
				sm.id, sm.canonical_number, sm.title, sm.release_date, sm.matched_content_id,
				sm.status, sm.confidence, smi.source, smi.source_movie_id, smi.source_url,
				sma.local_actress_id, sma.actress_name, sm.updated_at
			FROM supplement_movies sm
			LEFT JOIN supplement_movie_identities smi ON smi.supplement_movie_id = sm.id
			LEFT JOIN supplement_movie_actresses sma ON sma.supplement_movie_id = sm.id
			%s
			ORDER BY sm.id, smi.source NULLS LAST, sma.local_actress_id NULLS LAST, sma.actress_name NULLS LAST
		) movies
		ORDER BY updated_at DESC, id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argIndex, argIndex+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	movies := []SupplementMovieSummary{}
	for rows.Next() {
		movie, err := scanSupplementMovieSummary(rows)
		if err != nil {
			return nil, 0, err
		}
		movies = append(movies, movie)
	}
	return movies, totalCount, rows.Err()
}

func (r *supplementRepository) GetSupplementStats(ctx context.Context) (SupplementStats, error) {
	stats := SupplementStats{JobsByStatus: map[string]int{}}
	rows, err := r.pool.Query(ctx, `SELECT status, COUNT(*) FROM source_fetch_jobs GROUP BY status`)
	if err != nil {
		return stats, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return stats, err
		}
		stats.JobsByStatus[status] = count
	}
	if err := rows.Err(); err != nil {
		return stats, err
	}

	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM source_filmography_items`).Scan(&stats.TotalSourceItems); err != nil {
		return stats, err
	}
	if err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*), COUNT(*) FILTER (WHERE matched_content_id IS NOT NULL), COUNT(*) FILTER (WHERE matched_content_id IS NULL)
		FROM supplement_movies
	`).Scan(&stats.TotalMovies, &stats.MatchedR18, &stats.SupplementOnly); err != nil {
		return stats, err
	}
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM resolved_videos`).Scan(&stats.ResolvedVideos); err != nil {
		return stats, err
	}
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM resolved_video_actresses`).Scan(&stats.ResolvedActressLinks); err != nil {
		return stats, err
	}
	return stats, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSupplementJob(row rowScanner) (SupplementJob, error) {
	var job SupplementJob
	err := row.Scan(
		&job.ID, &job.Source, &job.JobType, &job.LocalActressID, &job.SourceActorID, &job.SourceActorName, &job.SourceMovieID,
		&job.Status, &job.StartedAt, &job.FinishedAt, &job.LastError, &job.TotalFound, &job.InsertedCount, &job.UpdatedCount,
		&job.SupplementCreated, &job.MatchedR18, &job.ResolvedRefreshed, &job.CreatedAt,
	)
	return job, err
}

func scanSupplementMovieSummary(row rowScanner) (SupplementMovieSummary, error) {
	var movie SupplementMovieSummary
	var releaseDate interface{}
	err := row.Scan(
		&movie.ID, &movie.CanonicalNumber, &movie.Title, &releaseDate, &movie.MatchedContentID,
		&movie.Status, &movie.Confidence, &movie.Source, &movie.SourceMovieID, &movie.SourceURL,
		&movie.LocalActressID, &movie.ActressName, &movie.UpdatedAt,
	)
	if err != nil {
		return movie, err
	}
	if td, ok := releaseDate.(time.Time); ok {
		formatted := td.Format("2006-01-02")
		movie.ReleaseDate = &formatted
	}
	if movie.CanonicalNumber != nil {
		dvdID := displayDVDID(*movie.CanonicalNumber)
		if dvdID != "" {
			movie.DvdID = &dvdID
		}
	}
	return movie, nil
}

func truncateString(v string, limit int) string {
	if len(v) <= limit {
		return v
	}
	return v[:limit]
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
