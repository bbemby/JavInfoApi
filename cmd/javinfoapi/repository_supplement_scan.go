package main

import (
	"fmt"
	"strings"
	"time"
)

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
		&movie.CoverURL, &movie.CoverThumbURL, &movie.RuntimeMins, &movie.MakerName, &movie.CategoryNames,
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
