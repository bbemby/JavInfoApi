package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"strconv"
	"strings"
	"time"
)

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

func movieDetailFieldValues(detail MovieDetail) (map[string]string, error) {
	fields := map[string]string{
		"title":             detail.Title,
		"raw_number":        detail.RawNumber,
		"normalized_number": detail.NormalizedNumber,
		"display_number":    detail.DisplayNumber,
		"maker_name":        detail.MakerName,
		"label_name":        detail.LabelName,
		"series_name":       detail.SeriesName,
		"summary":           cleanPlainSummaryText(detail.Summary),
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
	if detail.Score != nil {
		fields["score"] = strconv.FormatFloat(*detail.Score, 'f', -1, 64)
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
