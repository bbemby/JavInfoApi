package main

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"strings"
)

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

func (r *supplementRepository) GetActressFilmographyNumbers(ctx context.Context, actressID int, source string) ([]string, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT normalized_number
		FROM source_filmography_items
		WHERE local_actress_id = $1 AND source = $2
		  AND normalized_number IS NOT NULL AND normalized_number <> ''
	`, actressID, normalizeSourceName(source))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	numbers := []string{}
	for rows.Next() {
		var number string
		if err := rows.Scan(&number); err != nil {
			return nil, err
		}
		numbers = append(numbers, number)
	}
	return numbers, rows.Err()
}

func (r *supplementRepository) GetSupplementActressCoverage(ctx context.Context, actressID int) (SupplementActressCoverage, error) {
	coverage := SupplementActressCoverage{
		ActressID:    actressID,
		AnchorSource: anchorFilmographySource,
		PerSource:    []SupplementSourceCoverage{},
	}

	rows, err := r.pool.Query(ctx, `
		SELECT source, COUNT(DISTINCT normalized_number)
		FROM source_filmography_items
		WHERE local_actress_id = $1 AND normalized_number IS NOT NULL AND normalized_number <> ''
		GROUP BY source
		ORDER BY source
	`, actressID)
	if err != nil {
		return coverage, err
	}
	defer rows.Close()
	for rows.Next() {
		var item SupplementSourceCoverage
		if err := rows.Scan(&item.Source, &item.Count); err != nil {
			return coverage, err
		}
		coverage.PerSource = append(coverage.PerSource, item)
		if item.Source == anchorFilmographySource {
			coverage.AnchorCount = item.Count
		}
	}
	if err := rows.Err(); err != nil {
		return coverage, err
	}

	if err := r.pool.QueryRow(ctx, `
		SELECT COUNT(DISTINCT normalized_number)
		FROM source_filmography_items
		WHERE local_actress_id = $1 AND normalized_number IS NOT NULL AND normalized_number <> ''
	`, actressID).Scan(&coverage.UnionReported); err != nil {
		return coverage, err
	}

	// CatalogCount is what actually merged into supplement_movies for this
	// actress (unverified non-anchor sources are deliberately excluded — they
	// never get resolved into supplement_movies).
	if err := r.pool.QueryRow(ctx, `
		SELECT COUNT(DISTINCT sm.canonical_number)
		FROM supplement_movies sm
		JOIN supplement_movie_actresses sma ON sma.supplement_movie_id = sm.id
		WHERE sma.local_actress_id = $1
		  AND sm.canonical_number IS NOT NULL AND sm.canonical_number <> ''
		  AND sm.status <> 'manual_ignored'
	`, actressID).Scan(&coverage.CatalogCount); err != nil {
		return coverage, err
	}

	coverage.NetNewOverAnchor = coverage.CatalogCount - coverage.AnchorCount
	if coverage.NetNewOverAnchor < 0 {
		coverage.NetNewOverAnchor = 0
	}
	return coverage, nil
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
