package main

import (
	"context"
	"encoding/json"
	"fmt"
)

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
