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

// EnsureCatalogMatchIndexes (re)creates the functional indexes that the
// supplement 番号 match lookup (findR18MatchCandidates) needs on the imported
// derived_video catalog. The predicate applies
//
//	regexp_replace(upper(coalesce(dvd_id,'')), '[-_[:space:]]', '', 'g')
//	upper(content_id)
//
// to every row, so without these exact-expression indexes each match
// sequential-scans all ~1.9M rows (~2.7s) — the dominant cost of filmography
// resolve and detail enrichment.
//
// Why here and not only in a SQL migration: a JavInfo import replaces the whole
// r18 database (the fresh dump carries only r18.dev's own indexes, not these
// app-specific ones), and imports are frequently a full restore that never runs
// the migration runner. This boot-time ensure — which every restart (including
// the post-import restart) executes — is the reliable path. Idempotent
// (IF NOT EXISTS) and a no-op before the catalog is first imported.
//
// Callers should run this in the background: on a fresh import the first
// CREATE INDEX scans the whole catalog (tens of seconds) and must not block
// boot. derived_video is read-only outside imports, so the brief write lock is
// harmless.
func (r *supplementRepository) EnsureCatalogMatchIndexes(ctx context.Context) error {
	var catalog *string
	if err := r.pool.QueryRow(ctx, `SELECT to_regclass('derived_video')::text`).Scan(&catalog); err != nil {
		return err
	}
	if catalog == nil {
		return nil // catalog not imported yet; nothing to index
	}
	// Only build when an index is actually missing — a fresh import drops them, a
	// normal restart leaves them in place, so steady-state boots are a no-op.
	var present int
	if err := r.pool.QueryRow(ctx, `
		SELECT count(*) FROM pg_indexes
		WHERE indexname IN ('idx_derived_video_dvd_norm', 'idx_derived_video_content_id_upper')
	`).Scan(&present); err != nil {
		return err
	}
	if present >= 2 {
		return nil
	}
	stmts := []string{
		`CREATE INDEX IF NOT EXISTS idx_derived_video_dvd_norm
			ON derived_video ((regexp_replace(upper(COALESCE(dvd_id, '')), '[-_[:space:]]', '', 'g')))`,
		`CREATE INDEX IF NOT EXISTS idx_derived_video_content_id_upper
			ON derived_video ((upper(content_id)))`,
		// Functional-index expression statistics are only gathered by ANALYZE;
		// without it the planner keeps sequential-scanning despite the index.
		`ANALYZE derived_video`,
	}
	for _, stmt := range stmts {
		if _, err := r.pool.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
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
