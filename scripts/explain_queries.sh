#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

SQL_FILE="${SQL_FILE:-scripts/explain_queries.sql}"
if [[ "${DRY_RUN:-0}" == "1" ]]; then
  declare -a REQUIRED_PROBES=(
    "videos list default order"
    "dvd lookup normalized"
    "dvd fallback ilike"
    "actress filter"
    "category filter"
    "supplement movie list"
  )
  for probe in "${REQUIRED_PROBES[@]}"; do
    if ! grep -F "\\echo '${probe}'" "$SQL_FILE" >/dev/null; then
      echo "missing explain probe: ${probe}" >&2
      exit 1
    fi
  done
  explain_count="$(grep -c '^EXPLAIN ' "$SQL_FILE")"
  if [[ "$explain_count" -lt "${#REQUIRED_PROBES[@]}" ]]; then
    echo "expected at least ${#REQUIRED_PROBES[@]} EXPLAIN statements, found ${explain_count}" >&2
    exit 1
  fi
  echo "explain query file ok: $SQL_FILE (${explain_count} probes)"
  exit 0
fi

DB_HOST="${DB_HOST:-localhost}"
DB_PORT="${DB_PORT:-5432}"
DB_USER="${DB_USER:-kongmei}"
DB_NAME="${DB_NAME:-r18}"

psql "host=${DB_HOST} port=${DB_PORT} user=${DB_USER} dbname=${DB_NAME}" -v ON_ERROR_STOP=1 -f "$SQL_FILE"
