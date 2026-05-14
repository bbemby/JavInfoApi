#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "==> go test ./..."
go test ./...

echo "==> validate openapi.json"
node -e "JSON.parse(require('fs').readFileSync('openapi.json','utf8')); console.log('openapi ok')"

echo "==> migration dry-run"
go run ./cmd/javinfoapi migrate --dry-run

echo "==> explain query dry-run"
DRY_RUN=1 ./scripts/explain_queries.sh

echo "==> git diff --check"
git diff --check

if [[ "${RUN_PERF_SMOKE:-0}" == "1" ]]; then
  echo "==> scripts/perf_smoke.sh"
  ./scripts/perf_smoke.sh
fi

echo "verify ok"
