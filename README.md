# JavInfoApi

A self-hosted metadata aggregation API with multi-source data support, optimized for high-performance queries and scalable deployment.

![Go](https://img.shields.io/badge/Go-1.21+-00ADD8?logo=go)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-15+-336791?logo=postgresql)

## Features

- **Multi-Source Metadata** — Aggregates content metadata from public DMM/FANZA-compatible sources
- **Flexible Search** — Query by ID, title, performer, maker, series, or category with full-text support
- **High Performance** — Built with Go for concurrent request handling
- **Rich Relationships** — Supports performers, makers, labels, series, and category associations
- **RESTful API** — Clean API design with OpenAPI specification

## Quick Start

### Prerequisites

- Go 1.21+
- PostgreSQL 15+

### Installation

```bash
# Clone repository
git clone https://github.com/Kongmei-ovo/JavInfoApi.git
cd JavInfoApi

# Copy configuration
cp .env.example .env
# Edit .env with your database credentials

# Build
go build -o JavInfoApi ./cmd/javinfoapi

# Run
./JavInfoApi
```

For local development, you can also run the API directly:

```bash
go run ./cmd/javinfoapi
```

The API will be available at `http://localhost:18080`.

### Docker

Build and run the API image locally:

```bash
docker build -t javinfoapi:test .
docker run --rm \
  -e APP_ENV=production \
  -e DB_HOST=host.docker.internal \
  -e DB_PORT=5432 \
  -e DB_USER=kongmei \
  -e DB_PASSWORD= \
  -e DB_NAME=r18 \
  -e SERVER_HOST=0.0.0.0 \
  -e SERVER_PORT=18080 \
  -e SUPPLEMENT_ADMIN_TOKEN=change-me \
  -p 18080:18080 \
  javinfoapi:test
```

The published image is `ghcr.io/kongmei-ovo/javinfoapi:<tag>`. The image keeps
`docs/sql` so migrations can run inside the container:

```bash
docker run --rm --env-file .env ghcr.io/kongmei-ovo/javinfoapi:<tag> migrate --dry-run
```

GitHub Actions builds the image on pushes to `main`, `v*` tags, and manual
dispatch. Pull requests build for validation without pushing.

Run a lightweight API smoke check against a local server:

```bash
BASE_URL=http://localhost:18080 ./scripts/perf_smoke.sh
```

Capture representative PostgreSQL query plans for high-frequency API paths:

```bash
./scripts/explain_queries.sh
```

Run the local verification checklist before release:

```bash
./scripts/verify.sh
```

Apply SQL migrations when setting up or upgrading a database:

```bash
./scripts/migrate.sh
```

Preview the migration files without touching the database:

```bash
./scripts/migrate.sh --dry-run
```

Applied migrations are recorded in `schema_migrations` with a SHA-256 checksum. Re-running migrations skips files whose recorded checksum still matches and fails fast if an already-applied file has changed.

## API Endpoints

### Content Search

```bash
GET /api/v1/videos/search?q=keyword          # Full-text search
GET /api/v1/videos/search?dvd_id=ABC-123    # By DVD identifier
GET /api/v1/videos/search?maker_id=1001     # By maker
GET /api/v1/videos/search?actress_name=Yui # By performer name
```

### Content Details

```bash
GET /api/v1/videos/{content_id}            # Full metadata
GET /api/v1/videos?page=1&page_size=20    # Paginated list
```

### Reference Data

```bash
GET /api/v1/actresses        # Performer directory
GET /api/v1/makers            # Maker directory
GET /api/v1/labels            # Label directory
GET /api/v1/series            # Series directory
GET /api/v1/categories        # Category directory
GET /api/v1/categories/stats  # Category statistics
```

### System

```bash
GET /api/v1/stats             # Database statistics
GET /api/v1/status            # API, DB pool, and source runtime status
GET /metrics                  # Prometheus-compatible process metrics
GET /health                   # Health check
```

## Configuration

Configure via environment variables or `.env` file:

| Variable | Default | Description |
|----------|---------|-------------|
| DB_HOST | localhost | Database host |
| DB_PORT | 5432 | Database port |
| DB_USER | kongmei | Database user |
| DB_PASSWORD | (empty) | Database password |
| DB_NAME | r18 | Database name |
| DB_MAX_CONN | 20 | Max connections |
| DB_MIN_CONN | 5 | Min connections |
| APP_ENV | development | Runtime environment; `production` enables stricter startup validation |
| SERVER_HOST | 0.0.0.0 | Listen address |
| SERVER_PORT | 18080 | Listen port |
| SUPPLEMENT_ADMIN_TOKEN | (empty) | Admin token for supplement management endpoints; required when `APP_ENV=production` |
| CORS_ALLOW_ORIGINS | (empty) | Comma-separated CORS origins; empty keeps the default `*` behavior |
| REQUEST_SLOW_LOG_MS | 500 | Slow request log threshold in milliseconds; set 0 to log every request |
| ENABLE_PPROF | false | Enable `/debug/pprof`; protected by `SUPPLEMENT_ADMIN_TOKEN` when configured |
| CACHE_TTL_SECONDS | 300 | TTL for low-risk API response cache; set 0 to disable |

`/metrics` exposes Prometheus text metrics for HTTP request counts/durations, query budget warnings, cache hit/miss/entries, and PostgreSQL pool state. Low-risk read endpoints such as `/api/v1/stats`, `/api/v1/categories/stats`, and maker/label/series/category lists use a short TTL cache by default; pass `cache=0` to bypass it. When `ENABLE_PPROF=true`, `/debug/pprof` is registered for profiling; configure `SUPPLEMENT_ADMIN_TOKEN` before exposing it outside a trusted local network. In production, startup fails unless supplement admin routes and pprof are protected by an admin token.

## Project Structure

```
JavInfoApi/
├── cmd/
│   └── javinfoapi/  # Application entry point and package-local code
├── docs/            # Design notes and SQL migrations
├── scripts/         # Local verification and smoke checks
├── API.md           # API documentation
├── openapi.json     # OpenAPI specification
└── .env.example     # Configuration template
```

## License

MIT


