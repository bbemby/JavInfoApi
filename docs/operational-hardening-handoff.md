# Operational Hardening Handoff

This note summarizes the lifecycle, migration, CI, and performance tooling added during the hardening pass.

## What Changed

- Startup is split across `main.go`, `app.go`, `router.go`, `config.go`, and `cli.go`.
- Supplement workers inherit shutdown cancellation and interrupted jobs are requeued instead of being counted as provider failures.
- Production startup validates `SUPPLEMENT_ADMIN_TOKEN`; CORS can be restricted with `CORS_ALLOW_ORIGINS`.
- SQL migrations run through `go run ./cmd/javinfoapi migrate` or `scripts/migrate.sh`.
- Applied migrations are tracked in `schema_migrations` with SHA-256 checksums.
- `scripts/verify.sh` now runs tests, OpenAPI JSON parsing, migration dry-run, explain-query dry-run, and whitespace checks.
- GitHub Actions runs the same verify script without requiring a database.
- `scripts/perf_smoke.sh` covers the normal read paths plus supplement movie listing.
- `scripts/explain_queries.sh` captures representative PostgreSQL plans for the expensive read paths.

## Deployment Checklist

1. Set `APP_ENV=production` and configure `SUPPLEMENT_ADMIN_TOKEN`.
2. Set `CORS_ALLOW_ORIGINS` to the UI origin when exposing the API outside a trusted local network.
3. Run `./scripts/migrate.sh --dry-run` to inspect migration files and checksums.
4. Run `./scripts/migrate.sh` against the target database.
5. Start the API and check `/health`, `/api/v1/status`, and `/metrics`.
6. Run `BASE_URL=http://host:port ./scripts/perf_smoke.sh` against the deployed API.
7. When tuning indexes, run `./scripts/explain_queries.sh` against a populated database and compare plans before and after changes.

## Follow-Up Boundaries

- Keep future package moves behavior-preserving and module-scoped; avoid moving repository, provider, and handler code in one commit.
- Prefer adding provider contract tests before registering a new source in `DefaultSourceRegistry`.
- Treat migration checksum mismatches as deployment blockers; add a new migration file instead of editing an applied one.
- Keep live provider smoke checks opt-in because external sites and proxies are not stable CI dependencies.
