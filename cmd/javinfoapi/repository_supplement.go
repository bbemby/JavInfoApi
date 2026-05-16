package main

import (
	"context"
	"fmt"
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
	err := r.pool.QueryRow(ctx, fmt.Sprintf(`
		SELECT a.id, a.name_romaji, a.name_kanji, a.name_kana, %s
		FROM derived_actress a
		%s
		WHERE a.id = $1
	`, effectiveActressImageSQL("a", actressAvatarOverrideAlias), actressAvatarOverrideJoinSQL("a", actressAvatarOverrideAlias)), id).Scan(&a.ID, &a.NameRomaji, &a.NameKanji, &a.NameKana, &a.ImageURL)
	return a, err
}
