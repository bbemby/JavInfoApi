package main

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const minReadOnlySupplementCandidateScore = 90

type supplementMovieVideoCandidate struct {
	SupplementMovieID  int64
	CandidateContentID string
	Score              float64
	Status             string
}

func loadVideoSupplementFields(ctx context.Context, video *Video) {
	if video == nil {
		return
	}
	applySupplementResolvedFields(video, nil)
	supplementID, err := findSupplementMovieIDForVideo(ctx, video)
	if err != nil || supplementID == 0 {
		return
	}
	fields, err := loadSupplementFieldCandidates(ctx, supplementID)
	if err != nil {
		return
	}
	applySupplementResolvedFields(video, fields)
}

func findSupplementMovieIDForVideo(ctx context.Context, video *Video) (int64, error) {
	if video == nil || strings.TrimSpace(video.ContentID) == "" {
		return 0, nil
	}
	var supplementID int64
	err := pool.QueryRow(ctx, `
		SELECT id
		FROM supplement_movies
		WHERE matched_content_id = $1
		  AND status <> 'manual_ignored'
		  AND match_status <> 'manual_ignored'
		ORDER BY confidence DESC, updated_at DESC, id
		LIMIT 1
	`, video.ContentID).Scan(&supplementID)
	if err == nil {
		return supplementID, nil
	}
	if err != pgx.ErrNoRows {
		return 0, err
	}

	candidates, err := loadSupplementMovieCandidatesForVideo(ctx, video.ContentID)
	if err != nil {
		return 0, err
	}
	if selected, ok := selectSupplementMovieCandidateForVideo(candidates, video.ContentID); ok {
		return selected, nil
	}
	if len(candidates) > 0 {
		return 0, nil
	}

	profile := BuildMovieNumberProfile(firstNonEmptyString(derefString(video.DvdID), video.ContentID), "")
	if profile.CanonicalNumber == "" {
		return 0, nil
	}
	err = pool.QueryRow(ctx, `
		SELECT id
		FROM supplement_movies
		WHERE canonical_number = $1
		  AND status <> 'manual_ignored'
		  AND match_status <> 'manual_ignored'
		ORDER BY confidence DESC, updated_at DESC, id
		LIMIT 1
	`, profile.CanonicalNumber).Scan(&supplementID)
	if err == pgx.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return supplementID, nil
}

func loadSupplementMovieCandidatesForVideo(ctx context.Context, contentID string) ([]supplementMovieVideoCandidate, error) {
	rows, err := pool.Query(ctx, `
		SELECT smc.supplement_movie_id,
		       smc.candidate_content_id,
		       smc.score::double precision,
		       smc.status
		FROM supplement_movie_match_candidates smc
		JOIN supplement_movies sm ON sm.id = smc.supplement_movie_id
		WHERE sm.status <> 'manual_ignored'
		  AND sm.match_status <> 'manual_ignored'
		  AND smc.supplement_movie_id IN (
		      SELECT current.supplement_movie_id
		      FROM supplement_movie_match_candidates current
		      WHERE current.candidate_content_id = $1
		        AND current.status <> 'rejected'
		  )
		ORDER BY smc.supplement_movie_id, smc.score DESC, smc.candidate_content_id
	`, contentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	candidates := []supplementMovieVideoCandidate{}
	for rows.Next() {
		var candidate supplementMovieVideoCandidate
		if err := rows.Scan(&candidate.SupplementMovieID, &candidate.CandidateContentID, &candidate.Score, &candidate.Status); err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	return candidates, rows.Err()
}

func selectSupplementMovieCandidateForVideo(candidates []supplementMovieVideoCandidate, contentID string) (int64, bool) {
	contentID = strings.TrimSpace(strings.ToLower(contentID))
	if contentID == "" {
		return 0, false
	}
	type grouped struct {
		current  *supplementMovieVideoCandidate
		maxScore float64
	}
	bySupplement := map[int64]*grouped{}
	for i := range candidates {
		candidate := candidates[i]
		if candidate.SupplementMovieID == 0 || candidate.Status == MovieMatchCandidateStatusRejected {
			continue
		}
		group := bySupplement[candidate.SupplementMovieID]
		if group == nil {
			group = &grouped{}
			bySupplement[candidate.SupplementMovieID] = group
		}
		if candidate.Score > group.maxScore {
			group.maxScore = candidate.Score
		}
		if strings.EqualFold(strings.TrimSpace(candidate.CandidateContentID), contentID) {
			group.current = &candidates[i]
		}
	}

	var selected int64
	selectedScore := 0.0
	for supplementID, group := range bySupplement {
		if group.current == nil {
			continue
		}
		if group.current.Score < minReadOnlySupplementCandidateScore || group.current.Score < group.maxScore {
			continue
		}
		if selected == 0 || group.current.Score > selectedScore || (group.current.Score == selectedScore && supplementID < selected) {
			selected = supplementID
			selectedScore = group.current.Score
		}
	}
	return selected, selected != 0
}

func loadSupplementFieldCandidates(ctx context.Context, supplementID int64) (map[string][]FieldCandidate, error) {
	rows, err := pool.Query(ctx, `
		SELECT field_name, field_value, source, confidence::double precision, fetched_at
		FROM supplement_movie_field_values
		WHERE supplement_movie_id = $1
		ORDER BY field_name, source, fetched_at DESC
	`, supplementID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	fields := map[string][]FieldCandidate{}
	for rows.Next() {
		var fieldName string
		var candidate FieldCandidate
		if err := rows.Scan(&fieldName, &candidate.Value, &candidate.Source, &candidate.Confidence, &candidate.FetchedAt); err != nil {
			return nil, err
		}
		fields[fieldName] = append(fields[fieldName], candidate)
	}
	return fields, rows.Err()
}

func applySupplementResolvedFields(video *Video, fields map[string][]FieldCandidate) {
	if video == nil {
		return
	}
	resolver := NewFieldResolverFromRegistry(DefaultSourceRegistry())

	if !hasString(video.Summary) {
		if baseSummary := cleanPlainSummaryText(firstNonEmptyString(derefString(video.CommentJa), derefString(video.CommentEn))); baseSummary != "" {
			video.Summary = stringValue(baseSummary)
		} else if resolved := resolver.Resolve("summary", "", fields["summary"]); strings.TrimSpace(resolved.Value) != "" {
			if summary := cleanPlainSummaryText(resolved.Value); summary != "" {
				video.Summary = stringValue(summary)
				video.MetaProvider = stringValue(resolved.Source)
			}
		}
	}

	if video.Score == nil {
		if resolved := resolver.Resolve("score", "", fields["score"]); strings.TrimSpace(resolved.Value) != "" {
			if score, err := strconv.ParseFloat(strings.TrimSpace(resolved.Value), 64); err == nil {
				video.Score = &score
				if strings.TrimSpace(resolved.Source) != "" {
					video.MetaProvider = stringValue(resolved.Source)
				}
			}
		}
	}

	if video.RuntimeMins == nil {
		if resolved := resolver.Resolve("runtime_mins", "", fields["runtime_mins"]); strings.TrimSpace(resolved.Value) != "" {
			if runtime, err := strconv.Atoi(strings.TrimSpace(resolved.Value)); err == nil && runtime > 0 {
				video.RuntimeMins = &runtime
			}
		}
	}

	if !hasString(video.ReleaseDate) {
		if resolved := resolver.Resolve("release_date", "", fields["release_date"]); strings.TrimSpace(resolved.Value) != "" {
			if releaseDate := normalizedDateString(resolved.Value); releaseDate != "" {
				video.ReleaseDate = stringValue(releaseDate)
			}
		}
	}

	if !hasString(video.JacketFullURL) {
		if resolved := resolver.Resolve("cover_url", "", fields["cover_url"]); strings.TrimSpace(resolved.Value) != "" {
			video.JacketFullURL = stringValue(resolved.Value)
		}
	}

	if !hasString(video.JacketThumbURL) {
		if resolved := resolver.Resolve("cover_thumb_url", "", fields["cover_thumb_url"]); strings.TrimSpace(resolved.Value) != "" {
			video.JacketThumbURL = stringValue(resolved.Value)
		} else if hasString(video.JacketFullURL) {
			video.JacketThumbURL = video.JacketFullURL
		}
	}

	if !hasString(video.SampleURL) {
		if resolved := resolver.Resolve("sample_movie_url", "", fields["sample_movie_url"]); strings.TrimSpace(resolved.Value) != "" {
			video.SampleURL = stringValue(resolved.Value)
		}
	}

	if len(video.SampleImageURLs) == 0 {
		if resolved := resolver.Resolve("sample_image_urls", "", fields["sample_image_urls"]); strings.TrimSpace(resolved.Value) != "" {
			video.SampleImageURLs = parseSupplementStringArray(resolved.Value)
		}
	}
}

func parseSupplementStringArray(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func normalizedDateString(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if parsed, err := time.Parse("2006-01-02", raw); err == nil {
		return parsed.Format("2006-01-02")
	}
	return ""
}

func hasString(value *string) bool {
	return value != nil && strings.TrimSpace(*value) != ""
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func stringValue(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}
