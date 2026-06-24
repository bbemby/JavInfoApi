package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"strings"
)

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
			whereClause += " AND sm.cover_url IS NULL AND NOT EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name IN ('cover_url','cover_thumb_url') AND f.field_value <> '') AND NOT " + catalogHasCoverSQL
		} else {
			whereClause += " AND (sm.cover_url IS NOT NULL OR EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name IN ('cover_url','cover_thumb_url') AND f.field_value <> '') OR " + catalogHasCoverSQL + ")"
		}
	}
	if q.MissingRuntime != nil {
		if *q.MissingRuntime {
			whereClause += " AND NOT EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'runtime_mins' AND f.field_value <> '') AND NOT " + catalogHasRuntimeSQL
		} else {
			whereClause += " AND (EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'runtime_mins' AND f.field_value <> '') OR " + catalogHasRuntimeSQL + ")"
		}
	}
	if q.MissingMaker != nil {
		if *q.MissingMaker {
			whereClause += " AND NOT EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'maker_name' AND f.field_value <> '') AND NOT " + catalogHasMakerSQL
		} else {
			whereClause += " AND (EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'maker_name' AND f.field_value <> '') OR " + catalogHasMakerSQL + ")"
		}
	}
	if q.MissingCategories != nil {
		if *q.MissingCategories {
			whereClause += " AND NOT EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'category_names' AND f.field_value <> '') AND NOT " + catalogHasCategoriesSQL
		} else {
			whereClause += " AND (EXISTS (SELECT 1 FROM supplement_movie_field_values f WHERE f.supplement_movie_id = sm.id AND f.field_name = 'category_names' AND f.field_value <> '') OR " + catalogHasCategoriesSQL + ")"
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
			       source, source_movie_id, source_url, local_actress_id, actress_name, updated_at,
			       cover_url,
			       (SELECT f.field_value FROM supplement_movie_field_values f WHERE f.supplement_movie_id = movies.id AND f.field_name = 'cover_thumb_url' AND f.field_value <> '' ORDER BY f.confidence DESC, f.fetched_at DESC LIMIT 1) AS cover_thumb_url,
			       (SELECT f.field_value FROM supplement_movie_field_values f WHERE f.supplement_movie_id = movies.id AND f.field_name = 'runtime_mins' AND f.field_value <> '' ORDER BY f.confidence DESC, f.fetched_at DESC LIMIT 1) AS runtime_mins,
			       (SELECT f.field_value FROM supplement_movie_field_values f WHERE f.supplement_movie_id = movies.id AND f.field_name = 'maker_name' AND f.field_value <> '' ORDER BY f.confidence DESC, f.fetched_at DESC LIMIT 1) AS maker_name,
			       (SELECT f.field_value FROM supplement_movie_field_values f WHERE f.supplement_movie_id = movies.id AND f.field_name = 'category_names' AND f.field_value <> '' ORDER BY f.confidence DESC, f.fetched_at DESC LIMIT 1) AS category_names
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
				sma.local_actress_id, sma.actress_name, sm.updated_at, sm.cover_url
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
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()

	// Overlay the local catalog (GAV info) onto matched movies: a field the
	// catalog already has is reported as present, not as a gap. This is the
	// supplement view's "补全=只补我们没有的" contract — without it a fully
	// matched movie shows everything missing just because no 蛋源 job has
	// copied the data into the supplement scratch store.
	if err := applyJavInfoCatalogToSummaries(ctx, movies); err != nil {
		return nil, 0, err
	}
	return movies, totalCount, nil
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

	// Surface the matched local catalog as authoritative source "javinfo" so the
	// drawer shows the real field values (来源=JavInfo) instead of reporting
	// gaps for data we already own.
	if err := applyJavInfoToSources(ctx, &result); err != nil {
		return result, err
	}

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
