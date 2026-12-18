# JavInfoApi

JavInfoApi is a self-hosted Go data API backed by PostgreSQL. It provides
query, detail, supplement, and operational endpoints for JavHub or other trusted
clients.

![Go](https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-15+-336791?logo=postgresql)
![Docker](https://img.shields.io/badge/Docker-GHCR-2496ED?logo=docker)

## What Is Included

- Query endpoints with keyword, identifier, entity, and date filters
- Detail endpoints for records and related reference data
- Supplement management endpoints for source jobs and resolved data
- PostgreSQL migrations with checksum tracking
- Health, status, metrics, request IDs, slow-query warnings, and optional pprof
- Docker image suitable for standalone use or the JavHub compose stack

## Docker Image

Published image:

```bash
ghcr.io/kongmei-ovo/javinfoapi:<tag>
```

Default moving release tag:

```bash
ghcr.io/kongmei-ovo/javinfoapi:stable
```

Every push to `main` publishes `stable` plus an immutable automatic beta tag
such as `v1.2.0-beta.<github-run-number>`. Use `stable` for normal upgrades and
pin a generated beta tag when you need a fixed rollback target.

The image is built with a Go multi-stage Dockerfile. The runtime image contains
only the `JavInfoApi` binary, CA certificates, timezone data, and `docs/sql`
for migrations.

## Configuration

JavInfoApi is configured through environment variables or `.env`.

| Variable | Default | Description |
|----------|---------|-------------|
| `APP_ENV` | `development` | Runtime mode. `production` enables stricter startup validation. |
| `DB_HOST` | `localhost` | PostgreSQL host |
| `DB_PORT` | `5432` | PostgreSQL port |
| `DB_USER` | `kongmei` | PostgreSQL user |
| `DB_PASSWORD` | empty | PostgreSQL password |
| `DB_NAME` | `r18` | PostgreSQL database name |
| `DB_MAX_CONN` | `20` | Max PostgreSQL pool connections |
| `DB_MIN_CONN` | `5` | Min PostgreSQL pool connections |
| `SERVER_HOST` | `0.0.0.0` | Listen address |
| `SERVER_PORT` | `18080` | Listen port |
| `SUPPLEMENT_ADMIN_TOKEN` | empty | Required in production; protects supplement management and pprof routes |
| `CORS_ALLOW_ORIGINS` | empty | Comma-separated allowed origins. Empty preserves wildcard CORS behavior. |
| `REQUEST_SLOW_LOG_MS` | `500` | Slow request log threshold in milliseconds. `0` logs every request. |
| `ENABLE_PPROF` | `false` | Enables `/debug/pprof`; requires token in production. |
| `CACHE_TTL_SECONDS` | `300` | TTL for low-risk read response cache. `0` disables it. |
| `MAGNETS_ENABLED` | `true` | Enable the `/api/v1/magnets*` endpoints and `?magnets=1`. |
| `SUKEBEI_BASE_URL` | `https://sukebei.nyaa.si` | Sukebei base URL for the RSS magnet provider. |
| `JAVDB_CLI_BIN` | empty | Optional javdb-cli path (logged in); its magnets are merged first. |
| `MAGNET_CACHE_TTL_SECONDS` | `600` | TTL for the in-memory magnet cache. |
| `JAVBUS_MAGNETS_ENABLED` | `true` | JavBus magnet provider (auto-solves the driver-verify quiz once). |
| `JAVBUS_BASE_URL` | `https://www.javbus.com` | JavBus base URL. |
| `JAVBUS_COOKIE_FILE` | `data/javbus_dv_cookie.txt` | Where to persist the `dv=1` cookie across restarts (set empty to disable). |
| `JAVBUS_QUIZ_FILE` | empty | Optional JSON file `{"question keyword": "answer text"}` adding quiz answers without a rebuild. |
| `JAVBUS_DV_COOKIE` | empty | Supply `dv=1` directly (skips the quiz entirely; useful when the quiz changes). |

In production, set `APP_ENV=production` and a non-empty
`SUPPLEMENT_ADMIN_TOKEN`.

## Database Setup

The default database name is `r18`. Create it before running the service if your
PostgreSQL instance does not do that automatically:

```bash
createdb -h <db-host> -U <db-user> r18
```

Apply migrations for standalone JavInfoApi deployments:

```bash
./scripts/migrate.sh --dry-run
./scripts/migrate.sh
```

Inside the Docker image, use the same command through the binary:

```bash
docker run --rm --env-file .env ghcr.io/kongmei-ovo/javinfoapi:stable migrate --dry-run
docker run --rm --env-file .env ghcr.io/kongmei-ovo/javinfoapi:stable migrate
```

When JavInfoApi is deployed through JavHub's compose file, JavHub applies these
migrations automatically after a successful UI database import.

Migrations are loaded from `docs/sql` and recorded in `schema_migrations` with
SHA-256 checksums. If an already-applied migration file changes, startup
verification fails; add a new migration file instead of editing applied SQL.

## Standalone Docker Run

Example with an external PostgreSQL database:

```bash
docker run --rm \
  -e APP_ENV=production \
  -e DB_HOST=host.docker.internal \
  -e DB_PORT=5432 \
  -e DB_USER=javhub \
  -e DB_PASSWORD=change-me \
  -e DB_NAME=r18 \
  -e SERVER_HOST=0.0.0.0 \
  -e SERVER_PORT=18080 \
  -e SUPPLEMENT_ADMIN_TOKEN=change-me \
  -e CORS_ALLOW_ORIGINS=http://localhost:3000 \
  -p 18080:18080 \
  ghcr.io/kongmei-ovo/javinfoapi:stable
```

Health check:

```bash
curl -fsS http://localhost:18080/health
```

For the full JavHub + JavInfoApi + PostgreSQL deployment, use
`docker-compose.yml` in the JavHub repository.

## Local Development

```bash
git clone https://github.com/Kongmei-ovo/JavInfoApi.git
cd JavInfoApi
cp .env.example .env
```

Edit `.env`, then run:

```bash
go run ./cmd/javinfoapi migrate --dry-run
go run ./cmd/javinfoapi migrate
go run ./cmd/javinfoapi
```

The API listens on `http://localhost:18080` by default.

Build a local binary:

```bash
go build -o JavInfoApi ./cmd/javinfoapi
./JavInfoApi
```

## Verification

```bash
./scripts/verify.sh
```

The verification script runs Go tests, migration dry-run checks, OpenAPI JSON
validation, explain-query dry-run checks, and whitespace checks.

Run a lightweight smoke check against a running server:

```bash
BASE_URL=http://localhost:18080 ./scripts/perf_smoke.sh
```

Capture representative PostgreSQL plans:

```bash
./scripts/explain_queries.sh
```

## API Overview

Common endpoints:

```text
GET  /health
GET  /metrics
GET  /api/v1/status
GET  /api/v1/stats
GET  /api/v1/videos
GET  /api/v1/videos/search
GET  /api/v1/videos/{content_id}
GET  /api/v1/videos/{content_id}/magnets
GET  /api/v1/magnets?code={dvd_id}
POST /api/v1/magnets/batch
POST /api/v1/videos/batch
POST /api/v1/videos/lookup
GET  /api/v1/actresses
GET  /api/v1/actresses/{id}
GET  /api/v1/actresses/{id}/videos
GET  /api/v1/makers
GET  /api/v1/labels
GET  /api/v1/series
GET  /api/v1/categories
GET  /api/v1/directors
GET  /api/v1/actors
GET  /api/v1/authors
```

Full endpoint details and examples are in `API.md`.

## GitHub Actions

The repository includes:

- `CI`: starts PostgreSQL and runs `./scripts/verify.sh`
- `CodeQL`: strict Go analysis
- `Build Docker Image`: builds the runtime image

Docker images are pushed to GHCR on `main`, `v*` tags, and manual workflow
dispatch. Pull requests build for validation but do not push images.

## Project Structure

```text
JavInfoApi/
├── cmd/javinfoapi/       # application, handlers, repositories, CLI commands
├── docs/sql/             # SQL migrations copied into the Docker image
├── scripts/              # migration, verification, smoke, and explain helpers
├── API.md                # API reference
├── openapi.json          # OpenAPI specification
├── Dockerfile            # multi-stage Go image
└── .env.example          # local configuration template
```

## License

MIT
