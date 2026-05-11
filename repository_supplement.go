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

const supplementJobMaxAttempts = 3
const providerSmokeRunRetentionLimit = 200

type supplementRepository struct {
	pool *pgxpool.Pool
}

func newSupplementRepository(pool *pgxpool.Pool) *supplementRepository {
	return &supplementRepository{pool: pool}
}

func (r *supplementRepository) EnsureSupplementRuntimeSchema(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS supplement_source_health (
			source TEXT PRIMARY KEY,
			runtime_status TEXT NOT NULL DEFAULT 'unknown',
			success_count INTEGER NOT NULL DEFAULT 0,
			failure_count INTEGER NOT NULL DEFAULT 0,
			consecutive_failures INTEGER NOT NULL DEFAULT 0,
			last_success_at TIMESTAMPTZ,
			last_failure_at TIMESTAMPTZ,
			last_error_type TEXT,
			last_error TEXT,
			cooldown_until TIMESTAMPTZ,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS supplement_movie_manual_actions (
			id BIGSERIAL PRIMARY KEY,
			supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
			action TEXT NOT NULL,
			content_id TEXT,
			previous_status TEXT,
			previous_content_id TEXT,
			reason TEXT,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE INDEX IF NOT EXISTS idx_supplement_manual_actions_movie
			ON supplement_movie_manual_actions(supplement_movie_id, created_at DESC, id DESC);

		ALTER TABLE source_fetch_jobs
			ADD COLUMN IF NOT EXISTS attempt_count INTEGER NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS next_run_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

		CREATE INDEX IF NOT EXISTS idx_source_fetch_jobs_queued_claim
			ON source_fetch_jobs(status, next_run_at ASC, created_at ASC, id ASC)
			WHERE status = 'queued';

		CREATE INDEX IF NOT EXISTS idx_source_fetch_jobs_queued_ready
			ON source_fetch_jobs(next_run_at ASC, created_at ASC, id ASC)
			WHERE status = 'queued';

		CREATE TABLE IF NOT EXISTS provider_smoke_runs (
			id BIGSERIAL PRIMARY KEY,
			generated_at TIMESTAMPTZ NOT NULL,
			total INTEGER NOT NULL DEFAULT 0,
			ok_count INTEGER NOT NULL DEFAULT 0,
			failed_count INTEGER NOT NULL DEFAULT 0,
			request JSONB NOT NULL DEFAULT '{}'::jsonb,
			response JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE INDEX IF NOT EXISTS idx_provider_smoke_runs_created
			ON provider_smoke_runs(created_at DESC, id DESC);
	`)
	return err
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

	profile := filmographyItemNumberProfile(item)
	if profile.CanonicalNumber == "" {
		profile.CanonicalNumber = item.NormalizedNumber
	}
	if profile.CanonicalNumber == "" {
		profile.CanonicalNumber = normalizeMovieNumber(firstNonEmpty(item.RawNumber, item.SourceMovieID))
	}
	decision, err := matchSupplementMovie(ctx, tx, profile, MovieMatchInput{
		Source:      item.Source,
		Title:       item.Title,
		ReleaseDate: item.ReleaseDate,
		ActorNames:  item.ActorNames,
	})
	if err != nil {
		return ResolveOutcome{}, err
	}

	var supplementID int64
	created := false
	status := decision.MatchStatus
	if status == "" {
		status = MatchStatusSupplementOnly
	}
	confidence := decision.Confidence

	if item.Source != "" && item.SourceMovieID != "" {
		err = tx.QueryRow(ctx, `
			SELECT supplement_movie_id
			FROM supplement_movie_identities
			WHERE source = $1 AND source_movie_id = $2
			LIMIT 1
		`, item.Source, item.SourceMovieID).Scan(&supplementID)
		if err == nil {
			created = false
			if err := updateSupplementMovieSummaryFromFilmography(ctx, tx, supplementID, item, profile, decision); err != nil {
				return ResolveOutcome{}, err
			}
		} else if err != pgx.ErrNoRows {
			return ResolveOutcome{}, err
		}
	}

	if supplementID == 0 && profile.CanonicalNumber != "" {
		err = tx.QueryRow(ctx, `
			INSERT INTO supplement_movies (
				canonical_number, title, release_date, cover_url, matched_content_id,
				status, confidence, number_family, match_status, match_reason, updated_at
			)
			VALUES ($1,$2,$3,NULL,$4,$5,$6,$7,$8,$9,NOW())
			ON CONFLICT (canonical_number) WHERE canonical_number IS NOT NULL DO UPDATE SET
				title = COALESCE(supplement_movies.title, EXCLUDED.title),
				release_date = COALESCE(supplement_movies.release_date, EXCLUDED.release_date),
				matched_content_id = COALESCE(supplement_movies.matched_content_id, EXCLUDED.matched_content_id),
				status = CASE
					WHEN supplement_movies.status = 'manual_ignored' THEN supplement_movies.status
					WHEN supplement_movies.matched_content_id IS NOT NULL OR EXCLUDED.matched_content_id IS NOT NULL THEN 'matched_r18'
					ELSE EXCLUDED.status
				END,
				confidence = GREATEST(supplement_movies.confidence, EXCLUDED.confidence),
				number_family = COALESCE(supplement_movies.number_family, EXCLUDED.number_family),
				match_status = CASE
					WHEN supplement_movies.match_status = 'manual_ignored' THEN supplement_movies.match_status
					WHEN supplement_movies.matched_content_id IS NOT NULL OR EXCLUDED.matched_content_id IS NOT NULL THEN 'matched_r18'
					ELSE EXCLUDED.match_status
				END,
				match_reason = CASE
					WHEN supplement_movies.matched_content_id IS NOT NULL AND EXCLUDED.matched_content_id IS NULL THEN COALESCE(supplement_movies.match_reason, '已有匹配')
					ELSE COALESCE(EXCLUDED.match_reason, supplement_movies.match_reason)
				END,
				updated_at = NOW()
			RETURNING id, xmax = 0
		`, profile.CanonicalNumber, nullEmpty(item.Title), item.ReleaseDate, nullEmpty(decision.MatchedContentID),
			status, confidence, nullEmpty(string(profile.Family)), status, nullEmpty(decision.Reason)).Scan(&supplementID, &created)
	} else {
		if supplementID != 0 {
			err = nil
		} else {
			err = tx.QueryRow(ctx, `
				INSERT INTO supplement_movies (
					canonical_number, title, release_date, matched_content_id,
					status, confidence, number_family, match_status, match_reason, updated_at
				)
				VALUES (NULL,$1,$2,$3,$4,$5,$6,$7,$8,NOW())
				RETURNING id, true
			`, nullEmpty(item.Title), item.ReleaseDate, nullEmpty(decision.MatchedContentID), status,
				confidence, nullEmpty(string(profile.Family)), status, nullEmpty(decision.Reason)).Scan(&supplementID, &created)
		}
	}
	if err != nil {
		return ResolveOutcome{}, err
	}

	if err := upsertSupplementMatchCandidates(ctx, tx, supplementID, decision); err != nil {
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
	`, supplementID, item.Source, item.SourceMovieID, nullEmpty(item.SourceURL), nullEmpty(item.RawNumber), nullEmpty(profile.CanonicalNumber), confidence)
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
	return ResolveOutcome{SupplementMovieID: supplementID, CreatedSupplement: created, MatchedContentID: persistedMatchedContentID(ctx, r.pool, supplementID, decision.MatchedContentID)}, nil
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

func persistedMatchedContentID(ctx context.Context, pool *pgxpool.Pool, supplementID int64, fallback string) string {
	if supplementID == 0 || pool == nil {
		return fallback
	}
	var matchedContentID string
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(matched_content_id, '')
		FROM supplement_movies
		WHERE id = $1
	`, supplementID).Scan(&matchedContentID); err != nil {
		return fallback
	}
	if matchedContentID == "" {
		return fallback
	}
	return matchedContentID
}

func updateSupplementMovieSummaryFromFilmography(ctx context.Context, tx pgx.Tx, supplementID int64, item FilmographyItem, profile MovieNumberProfile, decision MovieMatchDecision) error {
	status := decision.MatchStatus
	if status == "" {
		status = MatchStatusSupplementOnly
	}
	_, err := tx.Exec(ctx, `
		UPDATE supplement_movies
		SET canonical_number = COALESCE(canonical_number, $2),
			title = COALESCE(title, $3),
			release_date = COALESCE(release_date, $4),
			matched_content_id = COALESCE(matched_content_id, $5),
			confidence = GREATEST(confidence, $6),
			number_family = COALESCE(number_family, $7),
			status = CASE
				WHEN status = 'manual_ignored' THEN status
				WHEN matched_content_id IS NOT NULL OR $5 IS NOT NULL THEN 'matched_r18'
				ELSE $8
			END,
			match_status = CASE
				WHEN match_status = 'manual_ignored' THEN match_status
				WHEN matched_content_id IS NOT NULL OR $5 IS NOT NULL THEN 'matched_r18'
				ELSE $8
			END,
			match_reason = CASE
				WHEN matched_content_id IS NOT NULL AND $5 IS NULL THEN COALESCE(match_reason, '已有匹配')
				ELSE COALESCE($9, match_reason)
			END,
			updated_at = NOW()
		WHERE id = $1
	`, supplementID, nullEmpty(profile.CanonicalNumber), nullEmpty(item.Title), item.ReleaseDate,
		nullEmpty(decision.MatchedContentID), decision.Confidence, nullEmpty(string(profile.Family)), status, nullEmpty(decision.Reason))
	return err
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
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	profile := movieDetailNumberProfile(detail)
	if profile.CanonicalNumber == "" {
		return 0, fmt.Errorf("movie detail has no usable identity: source=%s source_movie_id=%s", detail.Source, detail.SourceMovieID)
	}
	decision, err := matchSupplementMovie(ctx, tx, profile, MovieMatchInput{
		Source:      detail.Source,
		Title:       detail.Title,
		ReleaseDate: detail.ReleaseDate,
		ActorNames:  detail.ActorNames,
		MakerName:   detail.MakerName,
		LabelName:   detail.LabelName,
	})
	if err != nil {
		return 0, err
	}

	if detail.Source != "" && detail.SourceMovieID != "" {
		var supplementID int64
		err := tx.QueryRow(ctx, `
			SELECT supplement_movie_id
			FROM supplement_movie_identities
			WHERE source = $1 AND source_movie_id = $2
			LIMIT 1
		`, detail.Source, detail.SourceMovieID).Scan(&supplementID)
		if err == nil {
			if err := updateSupplementMovieSummaryFromDetail(ctx, tx, supplementID, detail, profile, decision); err != nil {
				return 0, err
			}
			if err := upsertSupplementMatchCandidates(ctx, tx, supplementID, decision); err != nil {
				return 0, err
			}
			if err := tx.Commit(ctx); err != nil {
				return 0, err
			}
			return supplementID, nil
		}
		if err != pgx.ErrNoRows {
			return 0, err
		}
	}

	status := decision.MatchStatus
	if status == "" {
		status = MatchStatusSupplementOnly
	}
	confidence := decision.Confidence

	var supplementID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO supplement_movies (
			canonical_number, title, release_date, cover_url, matched_content_id,
			status, confidence, number_family, match_status, match_reason, updated_at
		)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NOW())
		ON CONFLICT (canonical_number) WHERE canonical_number IS NOT NULL DO UPDATE SET
			title = COALESCE(EXCLUDED.title, supplement_movies.title),
			release_date = COALESCE(EXCLUDED.release_date, supplement_movies.release_date),
			cover_url = COALESCE(EXCLUDED.cover_url, supplement_movies.cover_url),
			matched_content_id = COALESCE(supplement_movies.matched_content_id, EXCLUDED.matched_content_id),
			status = CASE
				WHEN supplement_movies.status = 'manual_ignored' THEN supplement_movies.status
				WHEN supplement_movies.matched_content_id IS NOT NULL OR EXCLUDED.matched_content_id IS NOT NULL THEN 'matched_r18'
				ELSE EXCLUDED.status
			END,
			confidence = GREATEST(supplement_movies.confidence, EXCLUDED.confidence),
			number_family = COALESCE(supplement_movies.number_family, EXCLUDED.number_family),
			match_status = CASE
				WHEN supplement_movies.match_status = 'manual_ignored' THEN supplement_movies.match_status
				WHEN supplement_movies.matched_content_id IS NOT NULL OR EXCLUDED.matched_content_id IS NOT NULL THEN 'matched_r18'
				ELSE EXCLUDED.match_status
			END,
			match_reason = CASE
				WHEN supplement_movies.matched_content_id IS NOT NULL AND EXCLUDED.matched_content_id IS NULL THEN COALESCE(supplement_movies.match_reason, '已有匹配')
				ELSE COALESCE(EXCLUDED.match_reason, supplement_movies.match_reason)
			END,
			updated_at = NOW()
		RETURNING id
	`, profile.CanonicalNumber, nullEmpty(detail.Title), detail.ReleaseDate, nullEmpty(firstNonEmpty(detail.CoverURL, detail.CoverThumbURL)),
		nullEmpty(decision.MatchedContentID), status, confidence, nullEmpty(string(profile.Family)), status, nullEmpty(decision.Reason)).Scan(&supplementID)
	if err != nil {
		return 0, err
	}

	if err := upsertSupplementMatchCandidates(ctx, tx, supplementID, decision); err != nil {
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
			nullEmpty(detail.RawNumber), nullEmpty(profile.CanonicalNumber), confidence)
		if err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return supplementID, nil
}

func updateSupplementMovieSummaryFromDetail(ctx context.Context, tx pgx.Tx, supplementID int64, detail MovieDetail, profile MovieNumberProfile, decision MovieMatchDecision) error {
	status := decision.MatchStatus
	if status == "" {
		status = MatchStatusSupplementOnly
	}
	_, err := tx.Exec(ctx, `
		UPDATE supplement_movies
		SET title = COALESCE($2, title),
			release_date = COALESCE($3, release_date),
			cover_url = COALESCE($4, cover_url),
			matched_content_id = COALESCE(matched_content_id, $5),
			confidence = GREATEST(confidence, $6),
			number_family = COALESCE(number_family, $7),
			status = CASE
				WHEN status = 'manual_ignored' THEN status
				WHEN matched_content_id IS NOT NULL OR $5 IS NOT NULL THEN 'matched_r18'
				ELSE $8
			END,
			match_status = CASE
				WHEN match_status = 'manual_ignored' THEN match_status
				WHEN matched_content_id IS NOT NULL OR $5 IS NOT NULL THEN 'matched_r18'
				ELSE $8
			END,
			match_reason = CASE
				WHEN matched_content_id IS NOT NULL AND $5 IS NULL THEN COALESCE(match_reason, '已有匹配')
				ELSE COALESCE($9, match_reason)
			END,
			updated_at = NOW()
		WHERE id = $1
	`, supplementID, nullEmpty(detail.Title), detail.ReleaseDate, nullEmpty(firstNonEmpty(detail.CoverURL, detail.CoverThumbURL)),
		nullEmpty(decision.MatchedContentID), decision.Confidence, nullEmpty(string(profile.Family)), status, nullEmpty(decision.Reason))
	return err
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
	titleOrder := supplementFieldPriorityOrderSQL("title")
	releaseOrder := supplementFieldPriorityOrderSQL("release_date")
	runtimeOrder := supplementFieldPriorityOrderSQL("runtime_mins")
	coverOrder := supplementFieldPriorityOrderSQL("cover_url")
	coverThumbOrder := supplementFieldPriorityOrderSQL("cover_thumb_url")
	sampleOrder := supplementFieldPriorityOrderSQL("sample_movie_url")
	result, err := r.pool.Exec(ctx, fmt.Sprintf(`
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
	`, titleOrder, releaseOrder, runtimeOrder, coverOrder, coverThumbOrder, sampleOrder), supplementMovieID)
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

func filmographyItemNumberProfile(item FilmographyItem) MovieNumberProfile {
	raw := firstNonEmpty(item.RawNumber, item.NormalizedNumber, item.SourceMovieID)
	return BuildMovieNumberProfile(raw, item.Source)
}

func movieDetailNumberProfile(detail MovieDetail) MovieNumberProfile {
	raw := firstNonEmpty(detail.RawNumber, detail.DisplayNumber, detail.NormalizedNumber, detail.SourceMovieID)
	return BuildMovieNumberProfile(raw, detail.Source)
}

func matchSupplementMovie(ctx context.Context, tx pgx.Tx, profile MovieNumberProfile, input MovieMatchInput) (MovieMatchDecision, error) {
	candidates, err := findR18MatchCandidates(ctx, tx, profile)
	if err != nil {
		return MovieMatchDecision{}, err
	}
	if err := loadR18CandidateEvidence(ctx, tx, candidates); err != nil {
		return MovieMatchDecision{}, err
	}
	return DecideMovieMatch(profile, input, candidates), nil
}

func findR18MatchCandidates(ctx context.Context, tx pgx.Tx, profile MovieNumberProfile) ([]r18MovieCandidate, error) {
	aliases := profileMatchAliasValues(profile)
	if len(aliases) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT v.content_id, COALESCE(v.dvd_id, ''), COALESCE(v.title_en, ''), COALESCE(v.title_ja, ''), v.release_date,
		       COALESCE(m.name_en, m.name_ja, ''), COALESCE(l.name_en, l.name_ja, '')
		FROM derived_video v
		LEFT JOIN derived_maker m ON m.id = v.maker_id
		LEFT JOIN derived_label l ON l.id = v.label_id
		WHERE regexp_replace(upper(COALESCE(v.dvd_id, '')), '[-_[:space:]]', '', 'g') = ANY($1::text[])
		   OR upper(v.content_id) = ANY($1::text[])
		ORDER BY v.content_id
		LIMIT 30
	`, aliases)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	candidates := []r18MovieCandidate{}
	for rows.Next() {
		var candidate r18MovieCandidate
		if err := rows.Scan(&candidate.ContentID, &candidate.DvdID, &candidate.TitleEn, &candidate.TitleJa, &candidate.ReleaseDate, &candidate.MakerName, &candidate.LabelName); err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	return candidates, rows.Err()
}

func profileMatchAliasValues(profile MovieNumberProfile) []string {
	seen := map[string]struct{}{}
	out := []string{}
	add := func(value string) {
		value = normalizeMovieAliasValue(value)
		if value == "" {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	add(profile.CanonicalNumber)
	add(profile.DisplayNumber)
	for _, alias := range profile.Aliases {
		add(alias.Normalized)
	}
	for _, candidate := range r18ContentIDCandidates(profile.CanonicalNumber) {
		add(candidate)
	}
	return out
}

func loadR18CandidateEvidence(ctx context.Context, tx pgx.Tx, candidates []r18MovieCandidate) error {
	if len(candidates) == 0 {
		return nil
	}
	contentIDs := make([]string, 0, len(candidates))
	index := map[string]int{}
	for i, candidate := range candidates {
		contentIDs = append(contentIDs, candidate.ContentID)
		index[candidate.ContentID] = i
	}
	rows, err := tx.Query(ctx, `
		SELECT va.content_id, COALESCE(a.name_kanji, a.name_romaji, a.name_kana, '')
		FROM derived_video_actress va
		JOIN derived_actress a ON a.id = va.actress_id
		WHERE va.content_id = ANY($1::text[])
		ORDER BY va.content_id, va.ordinality
	`, contentIDs)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var contentID string
		var actressName string
		if err := rows.Scan(&contentID, &actressName); err != nil {
			return err
		}
		i, ok := index[contentID]
		if !ok || strings.TrimSpace(actressName) == "" {
			continue
		}
		candidates[i].ActressNames = append(candidates[i].ActressNames, actressName)
	}
	return rows.Err()
}

func upsertSupplementMatchCandidates(ctx context.Context, tx pgx.Tx, supplementID int64, decision MovieMatchDecision) error {
	if len(decision.Candidates) == 0 {
		_, err := tx.Exec(ctx, `DELETE FROM supplement_movie_match_candidates WHERE supplement_movie_id = $1`, supplementID)
		return err
	}
	seenCandidates := make([]string, 0, len(decision.Candidates))
	for i := range decision.Candidates {
		candidate := decision.Candidates[i]
		status := candidate.Status
		if status == "" {
			status = MovieMatchCandidateStatusCandidate
		}
		reasonsJSON, err := matchCandidateReasonsJSON(candidate)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO supplement_movie_match_candidates (
				supplement_movie_id, candidate_content_id, score, status, reasons_json, updated_at
			) VALUES ($1,$2,$3,$4,$5,NOW())
			ON CONFLICT (supplement_movie_id, candidate_content_id) DO UPDATE SET
				score = EXCLUDED.score,
				status = EXCLUDED.status,
				reasons_json = EXCLUDED.reasons_json,
				updated_at = NOW()
		`, supplementID, candidate.ContentID, candidate.Score, status, reasonsJSON); err != nil {
			return err
		}
		seenCandidates = append(seenCandidates, candidate.ContentID)
	}
	_, err := tx.Exec(ctx, `
		DELETE FROM supplement_movie_match_candidates
		WHERE supplement_movie_id = $1
		  AND NOT (candidate_content_id = ANY($2::text[]))
	`, supplementID, seenCandidates)
	return err
}

func findR18ContentID(ctx context.Context, tx pgx.Tx, normalizedNumber string) (string, error) {
	if normalizedNumber == "" {
		return "", nil
	}
	profile := BuildMovieNumberProfile(normalizedNumber, "")
	decision, err := matchSupplementMovie(ctx, tx, profile, MovieMatchInput{})
	if err != nil {
		return "", err
	}
	return decision.MatchedContentID, nil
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
			COALESCE(v.dvd_id, CASE
				WHEN sm.canonical_number ~ '^FC2PPV[0-9]+$' THEN regexp_replace(sm.canonical_number, '^FC2PPV([0-9]+)$', 'FC2-PPV-\1')
				WHEN sm.canonical_number ~ '^[A-Z]+[0-9].*$' THEN regexp_replace(sm.canonical_number, '^([A-Z]+)([0-9].*)$', '\1-\2')
				ELSE sm.canonical_number
			END),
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
			       rv.jacket_thumb_url, rv.jacket_full_url, rv.service_code, rv.data_origin
			FROM (
				SELECT DISTINCT rv.resolved_id, rv.primary_content_id, rv.dvd_id, rv.canonical_number,
				       rv.title_en, rv.title_ja, rv.runtime_mins, rv.release_date,
				       rv.jacket_thumb_url, rv.jacket_full_url, rv.service_code, rv.data_origin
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
		&v.JacketThumbURL, &v.JacketFullURL, &serviceCode, &v.DataOrigin,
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
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
	`, source, jobType, actressID))
	if err != nil {
		if existing, existingErr := r.GetActiveSupplementJob(ctx, source, jobType, actressID); existingErr == nil {
			return existing, true, nil
		}
	}
	return job, false, err
}

func (r *supplementRepository) CreateSupplementMovieDetailJob(ctx context.Context, source, sourceMovieID string, localActressID int) (SupplementJob, bool, error) {
	if existing, err := r.GetActiveSupplementMovieDetailJob(ctx, source, sourceMovieID); err == nil {
		if localActressID > 0 && existing.LocalActressID == nil {
			updated, updateErr := r.setSupplementJobLocalActressID(ctx, existing.ID, localActressID)
			if updateErr != nil {
				return SupplementJob{}, false, updateErr
			}
			return updated, true, nil
		}
		return existing, true, nil
	} else if err != pgx.ErrNoRows {
		return SupplementJob{}, false, err
	}

	job, err := scanSupplementJob(r.pool.QueryRow(ctx, `
		INSERT INTO source_fetch_jobs (source, job_type, local_actress_id, source_movie_id, status, created_at)
		VALUES ($1,'movie_detail',NULLIF($3, 0),$2,'queued',NOW())
		RETURNING id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
	`, source, sourceMovieID, localActressID))
	if err != nil {
		if existing, existingErr := r.GetActiveSupplementMovieDetailJob(ctx, source, sourceMovieID); existingErr == nil {
			return existing, true, nil
		}
	}
	return job, false, err
}

func (r *supplementRepository) setSupplementJobLocalActressID(ctx context.Context, jobID int64, localActressID int) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		UPDATE source_fetch_jobs
		SET local_actress_id = COALESCE(local_actress_id, NULLIF($2, 0))
		WHERE id = $1
		RETURNING id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
	`, jobID, localActressID))
}

func (r *supplementRepository) GetActiveSupplementJob(ctx context.Context, source, jobType string, actressID int) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		SELECT id, source, job_type, local_actress_id, source_actor_id, source_actor_name, source_movie_id,
			status, started_at, finished_at, last_error, total_found, inserted_count, updated_count,
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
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
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
		FROM source_fetch_jobs
		WHERE source = $1 AND job_type = 'movie_detail' AND source_movie_id = $2 AND status IN ('queued', 'running')
		ORDER BY created_at DESC, id DESC
		LIMIT 1
	`, source, sourceMovieID))
}

func (r *supplementRepository) ClaimNextSupplementJob(ctx context.Context) (SupplementJob, error) {
	return scanSupplementJob(r.pool.QueryRow(ctx, `
		WITH next_job AS (
			SELECT id
			FROM source_fetch_jobs
			WHERE status = 'queued' AND next_run_at <= NOW()
			ORDER BY next_run_at ASC, created_at ASC, id ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		UPDATE source_fetch_jobs jobs
		SET status = 'running',
			started_at = COALESCE(started_at, NOW()),
			finished_at = NULL,
			last_error = NULL,
			attempt_count = attempt_count + 1
		FROM next_job
		WHERE jobs.id = next_job.id
		RETURNING jobs.id, jobs.source, jobs.job_type, jobs.local_actress_id, jobs.source_actor_id,
			jobs.source_actor_name, jobs.source_movie_id, jobs.status, jobs.started_at, jobs.finished_at,
			jobs.last_error, jobs.total_found, jobs.inserted_count, jobs.updated_count,
			jobs.supplement_created, jobs.matched_r18, jobs.resolved_refreshed, jobs.attempt_count,
			jobs.next_run_at, jobs.created_at
	`))
}

func (r *supplementRepository) NextQueuedSupplementJobRunAt(ctx context.Context) (*time.Time, error) {
	var nextRunAt *time.Time
	err := r.pool.QueryRow(ctx, `
		SELECT MIN(next_run_at)
		FROM source_fetch_jobs
		WHERE status = 'queued'
	`).Scan(&nextRunAt)
	if err != nil {
		return nil, err
	}
	return nextRunAt, nil
}

func (r *supplementRepository) MarkSupplementJobRunning(ctx context.Context, jobID int64) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'running', started_at = COALESCE(started_at, NOW()), last_error = NULL
		WHERE id = $1 AND status = 'queued'
	`, jobID)
	return err
}

func (r *supplementRepository) MarkSupplementJobSucceeded(ctx context.Context, jobID int64, result *SupplementFilmographyResult) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'succeeded', finished_at = NOW(), source_actor_name = $2,
			total_found = $3, inserted_count = $4, updated_count = $5,
			supplement_created = $6, matched_r18 = $7, resolved_refreshed = $8, last_error = NULL
		WHERE id = $1 AND status = 'running'
	`, jobID, result.ActressName, result.TotalFound, result.SourceInserted, result.SourceUpdated,
		result.SupplementCreated, result.MatchedR18, result.ResolvedRefreshed)
	return err
}

func (r *supplementRepository) MarkSupplementMovieDetailJobSucceeded(ctx context.Context, jobID int64, result *MovieDetailResult) error {
	totalFound := result.TotalFound
	if totalFound <= 0 {
		totalFound = 1
	}
	insertedCount := len(result.Details)
	if insertedCount == 0 {
		insertedCount = 1
	}
	warning := movieDetailResultWarning(result)
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'succeeded', finished_at = NOW(), source_movie_id = $2,
			total_found = $4, inserted_count = $5, updated_count = 0,
			supplement_created = 0, matched_r18 = 0, resolved_refreshed = $3, last_error = $6
		WHERE id = $1 AND status = 'running'
	`, jobID, result.SourceMovieID, result.ResolvedRefreshed, totalFound, insertedCount, nullableTruncatedString(warning, 4000))
	return err
}

func (r *supplementRepository) MarkSupplementJobFailed(ctx context.Context, jobID int64, jobErr error) error {
	errorText := truncateString(jobErr.Error(), 4000)
	if isRetryableSupplementJobError(jobErr) {
		result, err := r.pool.Exec(ctx, `
			UPDATE source_fetch_jobs
			SET status = 'queued',
				finished_at = NULL,
				started_at = NULL,
				last_error = $2,
				next_run_at = NOW() + ($3 * INTERVAL '1 second')
			WHERE id = $1 AND status = 'running' AND attempt_count < $4
		`, jobID, errorText, int64(supplementJobRetryDelay(jobErr).Seconds()), supplementJobMaxAttempts)
		if err != nil {
			return err
		}
		if result.RowsAffected() > 0 {
			return nil
		}
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'failed', finished_at = NOW(), last_error = $2
		WHERE id = $1 AND status IN ('queued', 'running')
	`, jobID, errorText)
	return err
}

func (r *supplementRepository) DeferSupplementJob(ctx context.Context, jobID int64, runAfter time.Time, reason string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'queued',
			started_at = NULL,
			finished_at = NULL,
			last_error = $2,
			next_run_at = $3,
			attempt_count = GREATEST(attempt_count - 1, 0)
		WHERE id = $1 AND status = 'running'
	`, jobID, truncateString(reason, 4000), runAfter)
	return err
}

func (r *supplementRepository) MarkStaleActiveSupplementJobsFailed(ctx context.Context, olderThan time.Duration) (int, error) {
	result, err := r.pool.Exec(ctx, `
		UPDATE source_fetch_jobs
		SET status = 'failed', finished_at = NOW(), last_error = 'stale active supplement job recovered'
		WHERE status = 'running' AND COALESCE(started_at, created_at) < NOW() - ($1 * INTERVAL '1 second')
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
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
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
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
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
			supplement_created, matched_r18, resolved_refreshed, attempt_count, next_run_at, created_at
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

func (r *supplementRepository) ManualMatchSupplementMovie(ctx context.Context, supplementID int64, contentID string, reason string) error {
	contentID = strings.TrimSpace(strings.ToLower(contentID))
	if contentID == "" {
		return fmt.Errorf("content_id is required")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM derived_video WHERE content_id = $1)`, contentID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return pgx.ErrNoRows
	}
	var previousStatus string
	var previousContentID *string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(match_status, status), matched_content_id
		FROM supplement_movies
		WHERE id = $1
		FOR UPDATE
	`, supplementID).Scan(&previousStatus, &previousContentID); err != nil {
		return err
	}
	result, err := tx.Exec(ctx, `
		UPDATE supplement_movies
		SET matched_content_id = $2,
			status = 'matched_r18',
			match_status = 'matched_r18',
			match_reason = COALESCE(NULLIF($3, ''), '人工确认匹配'),
			confidence = 1.000,
			updated_at = NOW()
		WHERE id = $1
	`, supplementID, contentID, strings.TrimSpace(reason))
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if err := insertSupplementManualAction(ctx, tx, supplementID, "match", &contentID, previousStatus, previousContentID, reason); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE supplement_movie_match_candidates
		SET status = CASE WHEN candidate_content_id = $2 THEN 'manual_matched' ELSE 'rejected' END,
			updated_at = NOW()
		WHERE supplement_movie_id = $1
	`, supplementID, contentID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO supplement_movie_match_candidates (
			supplement_movie_id, candidate_content_id, score, status, reasons_json, updated_at
		) VALUES ($1,$2,100,'manual_matched','{"manual": true}'::jsonb,NOW())
		ON CONFLICT (supplement_movie_id, candidate_content_id) DO UPDATE SET
			score = GREATEST(supplement_movie_match_candidates.score, EXCLUDED.score),
			status = EXCLUDED.status,
			reasons_json = EXCLUDED.reasons_json,
			updated_at = NOW()
	`, supplementID, contentID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM resolved_video_actresses WHERE resolved_id = 'supp:' || $1::text`, supplementID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM resolved_videos WHERE resolved_id = 'supp:' || $1::text`, supplementID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *supplementRepository) IgnoreSupplementMovie(ctx context.Context, supplementID int64, reason string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var previousStatus string
	var previousContentID *string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(match_status, status), matched_content_id
		FROM supplement_movies
		WHERE id = $1
		FOR UPDATE
	`, supplementID).Scan(&previousStatus, &previousContentID); err != nil {
		return err
	}
	result, err := tx.Exec(ctx, `
		UPDATE supplement_movies
		SET matched_content_id = NULL,
			status = 'manual_ignored',
			match_status = 'manual_ignored',
			match_reason = COALESCE(NULLIF($2, ''), '人工忽略'),
			updated_at = NOW()
		WHERE id = $1
	`, supplementID, strings.TrimSpace(reason))
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if err := insertSupplementManualAction(ctx, tx, supplementID, "ignore", nil, previousStatus, previousContentID, reason); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE supplement_movie_match_candidates
		SET status = 'rejected', updated_at = NOW()
		WHERE supplement_movie_id = $1
	`, supplementID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *supplementRepository) UnmatchSupplementMovie(ctx context.Context, supplementID int64, reason string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var previousStatus string
	var previousContentID *string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(match_status, status), matched_content_id
		FROM supplement_movies
		WHERE id = $1
		FOR UPDATE
	`, supplementID).Scan(&previousStatus, &previousContentID); err != nil {
		return err
	}
	result, err := tx.Exec(ctx, `
		UPDATE supplement_movies
		SET matched_content_id = NULL,
			status = CASE
				WHEN EXISTS (
					SELECT 1 FROM supplement_movie_match_candidates
					WHERE supplement_movie_id = $1 AND status <> 'rejected'
				) THEN 'candidate'
				ELSE 'supplement_only'
			END,
			match_status = CASE
				WHEN EXISTS (
					SELECT 1 FROM supplement_movie_match_candidates
					WHERE supplement_movie_id = $1 AND status <> 'rejected'
				) THEN 'candidate'
				ELSE 'supplement_only'
			END,
			match_reason = COALESCE(NULLIF($2, ''), '人工解除匹配'),
			confidence = LEAST(confidence, 0.900),
			updated_at = NOW()
		WHERE id = $1
	`, supplementID, strings.TrimSpace(reason))
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if err := insertSupplementManualAction(ctx, tx, supplementID, "unmatch", nil, previousStatus, previousContentID, reason); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE supplement_movie_match_candidates
		SET status = CASE WHEN status = 'manual_matched' THEN 'candidate' ELSE status END,
			updated_at = NOW()
		WHERE supplement_movie_id = $1
	`, supplementID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func insertSupplementManualAction(ctx context.Context, tx pgx.Tx, supplementID int64, action string, contentID *string, previousStatus string, previousContentID *string, reason string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO supplement_movie_manual_actions (
			supplement_movie_id, action, content_id, previous_status, previous_content_id, reason, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,NOW())
	`, supplementID, action, contentID, nullEmpty(previousStatus), previousContentID, nullEmpty(strings.TrimSpace(reason)))
	return err
}

func (r *supplementRepository) SupplementMovieActressIDs(ctx context.Context, supplementID int64) ([]int, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT local_actress_id
		FROM supplement_movie_actresses
		WHERE supplement_movie_id = $1 AND local_actress_id IS NOT NULL
		ORDER BY local_actress_id
	`, supplementID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *supplementRepository) GetSupplementMovieSources(ctx context.Context, supplementID int64) (SupplementMovieSources, error) {
	result := SupplementMovieSources{
		Identities:      []SupplementMovieIdentity{},
		Details:         []SupplementMovieSourceDetail{},
		FieldValues:     []SupplementMovieFieldValue{},
		ChosenFields:    []SupplementMovieFieldValue{},
		MatchCandidates: []SupplementMovieMatchCandidate{},
		ManualActions:   []SupplementMovieManualAction{},
	}

	var releaseDate interface{}
	err := r.pool.QueryRow(ctx, `
		SELECT sm.id, sm.canonical_number, sm.title, sm.release_date, sm.matched_content_id,
		       sm.status, sm.confidence, sm.number_family,
		       CASE
			       WHEN sm.matched_content_id IS NOT NULL THEN 'matched_r18'
			       ELSE COALESCE(sm.match_status, sm.status)
		       END AS match_status,
		       sm.match_reason,
		       COALESCE(candidate_counts.match_candidate_count, 0) AS match_candidate_count,
		       NULL::text AS source, NULL::text AS source_movie_id, NULL::text AS source_url,
		       NULL::integer AS local_actress_id, NULL::text AS actress_name, sm.updated_at
		FROM supplement_movies sm
		LEFT JOIN (
			SELECT supplement_movie_id, COUNT(*) FILTER (WHERE status <> 'rejected') AS match_candidate_count
			FROM supplement_movie_match_candidates
			WHERE supplement_movie_id = $1
			GROUP BY supplement_movie_id
		) candidate_counts ON candidate_counts.supplement_movie_id = sm.id
		WHERE sm.id = $1
	`, supplementID).Scan(
		&result.Movie.ID, &result.Movie.CanonicalNumber, &result.Movie.Title, &releaseDate,
		&result.Movie.MatchedContentID, &result.Movie.Status, &result.Movie.Confidence,
		&result.Movie.NumberFamily, &result.Movie.MatchStatus, &result.Movie.MatchReason,
		&result.Movie.MatchCandidateCount, &result.Movie.Source, &result.Movie.SourceMovieID,
		&result.Movie.SourceURL, &result.Movie.LocalActressID, &result.Movie.ActressName,
		&result.Movie.UpdatedAt,
	)
	if err != nil {
		return result, err
	}
	if formatted := formatDateValue(releaseDate); formatted != nil {
		result.Movie.ReleaseDate = formatted
	}
	if result.Movie.CanonicalNumber != nil {
		if dvdID := displayDVDID(*result.Movie.CanonicalNumber); dvdID != "" {
			result.Movie.DvdID = &dvdID
		}
	}

	identities, err := r.listSupplementMovieIdentities(ctx, supplementID)
	if err != nil {
		return result, err
	}
	result.Identities = identities

	details, err := r.listSupplementMovieSourceDetails(ctx, supplementID)
	if err != nil {
		return result, err
	}
	result.Details = details

	fieldValues, err := r.listSupplementMovieFieldValues(ctx, supplementID, false)
	if err != nil {
		return result, err
	}
	result.FieldValues = fieldValues

	chosenFields, err := r.listSupplementMovieFieldValues(ctx, supplementID, true)
	if err != nil {
		return result, err
	}
	result.ChosenFields = chosenFields

	matchCandidates, err := r.listSupplementMovieMatchCandidates(ctx, supplementID)
	if err != nil {
		return result, err
	}
	result.MatchCandidates = matchCandidates

	manualActions, err := r.listSupplementMovieManualActions(ctx, supplementID)
	if err != nil {
		return result, err
	}
	result.ManualActions = manualActions

	return result, nil
}

func (r *supplementRepository) listSupplementMovieIdentities(ctx context.Context, supplementID int64) ([]SupplementMovieIdentity, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT source, source_movie_id, source_url, raw_number, normalized_number, confidence, created_at
		FROM supplement_movie_identities
		WHERE supplement_movie_id = $1
		ORDER BY source, source_movie_id
	`, supplementID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	identities := []SupplementMovieIdentity{}
	for rows.Next() {
		var identity SupplementMovieIdentity
		if err := rows.Scan(&identity.Source, &identity.SourceMovieID, &identity.SourceURL, &identity.RawNumber, &identity.NormalizedNumber, &identity.Confidence, &identity.CreatedAt); err != nil {
			return nil, err
		}
		identities = append(identities, identity)
	}
	return identities, rows.Err()
}

func (r *supplementRepository) listSupplementMovieSourceDetails(ctx context.Context, supplementID int64) ([]SupplementMovieSourceDetail, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT d.source, d.source_movie_id, d.source_url, d.raw_number, d.normalized_number,
		       d.title, d.release_date, d.runtime_mins, d.cover_url, d.maker_name, d.label_name,
		       d.series_name, d.genres, d.actor_names, d.sample_image_urls, d.fetched_at
		FROM source_movie_details d
		JOIN supplement_movie_identities smi
		  ON smi.source = d.source AND smi.source_movie_id = d.source_movie_id
		WHERE smi.supplement_movie_id = $1
		ORDER BY d.source, d.source_movie_id
	`, supplementID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	details := []SupplementMovieSourceDetail{}
	for rows.Next() {
		var detail SupplementMovieSourceDetail
		var releaseDate interface{}
		if err := rows.Scan(
			&detail.Source, &detail.SourceMovieID, &detail.SourceURL, &detail.RawNumber,
			&detail.NormalizedNumber, &detail.Title, &releaseDate, &detail.RuntimeMins,
			&detail.CoverURL, &detail.MakerName, &detail.LabelName, &detail.SeriesName,
			&detail.Genres, &detail.ActorNames, &detail.SampleImageURLs, &detail.FetchedAt,
		); err != nil {
			return nil, err
		}
		detail.ReleaseDate = formatDateValue(releaseDate)
		details = append(details, detail)
	}
	return details, rows.Err()
}

func (r *supplementRepository) listSupplementMovieFieldValues(ctx context.Context, supplementID int64, chosenOnly bool) ([]SupplementMovieFieldValue, error) {
	query := `
		SELECT field_name, field_value, source, confidence, fetched_at
		FROM supplement_movie_field_values
		WHERE supplement_movie_id = $1
		ORDER BY field_name, source
	`
	if chosenOnly {
		query = fmt.Sprintf(`
			SELECT DISTINCT ON (field_name) field_name, field_value, source, confidence, fetched_at
			FROM supplement_movie_field_values
			WHERE supplement_movie_id = $1
			ORDER BY field_name, %s DESC, confidence DESC, fetched_at DESC, source
		`, supplementDynamicFieldPrioritySQL())
	}
	rows, err := r.pool.Query(ctx, query, supplementID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	values := []SupplementMovieFieldValue{}
	for rows.Next() {
		var value SupplementMovieFieldValue
		if err := rows.Scan(&value.FieldName, &value.FieldValue, &value.Source, &value.Confidence, &value.FetchedAt); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (r *supplementRepository) listSupplementMovieMatchCandidates(ctx context.Context, supplementID int64) ([]SupplementMovieMatchCandidate, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT candidate_content_id, score, status, reasons_json, updated_at
		FROM supplement_movie_match_candidates
		WHERE supplement_movie_id = $1
		ORDER BY score DESC, candidate_content_id
	`, supplementID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	candidates := []SupplementMovieMatchCandidate{}
	for rows.Next() {
		var candidate SupplementMovieMatchCandidate
		var reasons []byte
		if err := rows.Scan(&candidate.CandidateContentID, &candidate.Score, &candidate.Status, &reasons, &candidate.UpdatedAt); err != nil {
			return nil, err
		}
		if len(reasons) > 0 {
			candidate.ReasonsJSON = append(json.RawMessage(nil), reasons...)
		}
		candidates = append(candidates, candidate)
	}
	return candidates, rows.Err()
}

func (r *supplementRepository) listSupplementMovieManualActions(ctx context.Context, supplementID int64) ([]SupplementMovieManualAction, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT action, content_id, previous_status, previous_content_id, reason, created_at
		FROM supplement_movie_manual_actions
		WHERE supplement_movie_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT 20
	`, supplementID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	actions := []SupplementMovieManualAction{}
	for rows.Next() {
		var action SupplementMovieManualAction
		if err := rows.Scan(&action.Action, &action.ContentID, &action.PreviousStatus, &action.PreviousContentID, &action.Reason, &action.CreatedAt); err != nil {
			return nil, err
		}
		actions = append(actions, action)
	}
	return actions, rows.Err()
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

func (r *supplementRepository) UpsertSupplementSourceHealth(ctx context.Context, status SupplementSourceHealth) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO supplement_source_health (
			source, runtime_status, success_count, failure_count, consecutive_failures,
			last_success_at, last_failure_at, last_error_type, last_error, cooldown_until, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NOW())
		ON CONFLICT (source) DO UPDATE SET
			runtime_status = EXCLUDED.runtime_status,
			success_count = EXCLUDED.success_count,
			failure_count = EXCLUDED.failure_count,
			consecutive_failures = EXCLUDED.consecutive_failures,
			last_success_at = EXCLUDED.last_success_at,
			last_failure_at = EXCLUDED.last_failure_at,
			last_error_type = EXCLUDED.last_error_type,
			last_error = EXCLUDED.last_error,
			cooldown_until = EXCLUDED.cooldown_until,
			updated_at = NOW()
	`, status.Source, status.RuntimeStatus, status.SuccessCount, status.FailureCount, status.ConsecutiveFailures,
		status.LastSuccessAt, status.LastFailureAt, nullEmpty(status.LastErrorType), nullEmpty(status.LastError),
		status.CooldownUntil)
	return err
}

func (r *supplementRepository) ListSupplementSourceHealth(ctx context.Context) ([]SupplementSourceHealth, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT source, runtime_status, success_count, failure_count, consecutive_failures,
			last_success_at, last_failure_at, COALESCE(last_error_type, ''), COALESCE(last_error, ''), cooldown_until
		FROM supplement_source_health
		ORDER BY source
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SupplementSourceHealth{}
	for rows.Next() {
		var status SupplementSourceHealth
		if err := rows.Scan(&status.Source, &status.RuntimeStatus, &status.SuccessCount, &status.FailureCount,
			&status.ConsecutiveFailures, &status.LastSuccessAt, &status.LastFailureAt, &status.LastErrorType,
			&status.LastError, &status.CooldownUntil); err != nil {
			return nil, err
		}
		out = append(out, status)
	}
	return out, rows.Err()
}

func (r *supplementRepository) InsertProviderSmokeRun(ctx context.Context, req ProviderSmokeRequest, response ProviderSmokeResponse) (int64, error) {
	requestJSON, err := json.Marshal(req)
	if err != nil {
		return 0, err
	}
	responseJSON, err := json.Marshal(response)
	if err != nil {
		return 0, err
	}
	var id int64
	err = r.pool.QueryRow(ctx, `
		INSERT INTO provider_smoke_runs (
			generated_at, total, ok_count, failed_count, request, response, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,NOW())
		RETURNING id
	`, response.GeneratedAt, response.Total, response.OK, response.Failed, requestJSON, responseJSON).Scan(&id)
	return id, err
}

func (r *supplementRepository) PruneProviderSmokeRuns(ctx context.Context, keep int) (int64, error) {
	keep = clampProviderSmokeRunRetentionLimit(keep)
	result, err := r.pool.Exec(ctx, `
		DELETE FROM provider_smoke_runs
		WHERE id IN (
			SELECT id
			FROM provider_smoke_runs
			ORDER BY created_at DESC, id DESC
			OFFSET $1
		)
	`, keep)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected(), nil
}

func (r *supplementRepository) ListProviderSmokeRuns(ctx context.Context, limit int, source string) ([]ProviderSmokeRunSummary, error) {
	limit = clampProviderSmokeRunListLimit(limit)
	source = normalizeSourceName(source)
	args := []interface{}{}
	whereClause := ""
	if source != "" {
		whereClause = `
			WHERE request->>'source' = $1
				OR EXISTS (
					SELECT 1
					FROM jsonb_array_elements(response->'reports') AS report
					WHERE report->>'source' = $1
				)
		`
		args = append(args, source)
	}
	args = append(args, limit)
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, generated_at, total, ok_count, failed_count, request, response, created_at
		FROM provider_smoke_runs
		%s
		ORDER BY created_at DESC, id DESC
		LIMIT $%d
	`, whereClause, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := []ProviderSmokeRunSummary{}
	for rows.Next() {
		var run ProviderSmokeRunSummary
		var requestJSON []byte
		var responseJSON []byte
		if err := rows.Scan(&run.ID, &run.GeneratedAt, &run.Total, &run.OK, &run.Failed, &requestJSON, &responseJSON, &run.CreatedAt); err != nil {
			return nil, err
		}
		if len(requestJSON) > 0 {
			_ = json.Unmarshal(requestJSON, &run.Request)
		}
		if len(responseJSON) > 0 {
			_ = json.Unmarshal(responseJSON, &run.Response)
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func clampProviderSmokeRunListLimit(limit int) int {
	if limit < 1 {
		return 10
	}
	if limit > 50 {
		return 50
	}
	return limit
}

func clampProviderSmokeRunRetentionLimit(keep int) int {
	if keep < 1 {
		return providerSmokeRunRetentionLimit
	}
	return keep
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSupplementJob(row rowScanner) (SupplementJob, error) {
	var job SupplementJob
	err := row.Scan(
		&job.ID, &job.Source, &job.JobType, &job.LocalActressID, &job.SourceActorID, &job.SourceActorName, &job.SourceMovieID,
		&job.Status, &job.StartedAt, &job.FinishedAt, &job.LastError, &job.TotalFound, &job.InsertedCount, &job.UpdatedCount,
		&job.SupplementCreated, &job.MatchedR18, &job.ResolvedRefreshed, &job.AttemptCount, &job.NextRunAt, &job.CreatedAt,
	)
	return job, err
}

func scanSupplementMovieSummary(row rowScanner) (SupplementMovieSummary, error) {
	var movie SupplementMovieSummary
	var releaseDate interface{}
	err := row.Scan(
		&movie.ID, &movie.CanonicalNumber, &movie.Title, &releaseDate, &movie.MatchedContentID,
		&movie.Status, &movie.Confidence, &movie.NumberFamily, &movie.MatchStatus, &movie.MatchReason,
		&movie.MatchCandidateCount, &movie.Source, &movie.SourceMovieID, &movie.SourceURL,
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

func formatDateValue(value interface{}) *string {
	if value == nil {
		return nil
	}
	switch typed := value.(type) {
	case time.Time:
		formatted := typed.Format("2006-01-02")
		return &formatted
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil
		}
		formatted := typed
		if len(formatted) > len("2006-01-02") {
			formatted = formatted[:len("2006-01-02")]
		}
		return &formatted
	case []byte:
		raw := strings.TrimSpace(string(typed))
		if raw == "" {
			return nil
		}
		if len(raw) > len("2006-01-02") {
			raw = raw[:len("2006-01-02")]
		}
		return &raw
	default:
		raw := strings.TrimSpace(fmt.Sprint(typed))
		if raw == "" || raw == "<nil>" {
			return nil
		}
		if len(raw) > len("2006-01-02") {
			raw = raw[:len("2006-01-02")]
		}
		return &raw
	}
}

func truncateString(v string, limit int) string {
	if len(v) <= limit {
		return v
	}
	return v[:limit]
}

func nullableTruncatedString(v *string, limit int) *string {
	if v == nil {
		return nil
	}
	truncated := truncateString(*v, limit)
	return &truncated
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
