#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${BASE_URL:-http://localhost:18080}"
PAGE_SIZE="${PAGE_SIZE:-20}"
DVD_ID="${DVD_ID:-ABC-123}"
ACTRESS_ID="${ACTRESS_ID:-1}"
CATEGORY_ID="${CATEGORY_ID:-4025}"

declare -a REQUESTS=(
  "health|/health"
  "status|/api/v1/status"
  "videos_list_no_total|/api/v1/videos?include_total=0&page_size=${PAGE_SIZE}"
  "dvd_lookup_no_total|/api/v1/videos/search?dvd_id=${DVD_ID}&include_total=0&page_size=${PAGE_SIZE}"
  "actress_filter_no_total|/api/v1/videos/search?actress_id=${ACTRESS_ID}&include_total=0&page_size=${PAGE_SIZE}"
  "category_filter_no_total|/api/v1/videos/search?category_id=${CATEGORY_ID}&include_total=0&page_size=${PAGE_SIZE}"
  "supplement_movies_no_total|/api/v1/supplement/movies?include_total=0&page_size=${PAGE_SIZE}"
)

printf 'base_url=%s\n' "$BASE_URL"
printf 'name,status,time_total_ms,size,url\n'

for item in "${REQUESTS[@]}"; do
  name="${item%%|*}"
  path="${item#*|}"
  url="${BASE_URL}${path}"
  result="$(curl -sS -o /dev/null -w '%{http_code},%{time_total},%{size_download}' "$url")"
  status="${result%%,*}"
  rest="${result#*,}"
  seconds="${rest%%,*}"
  size="${rest#*,}"
  ms="$(awk -v seconds="$seconds" 'BEGIN { printf "%.0f", seconds * 1000 }')"
  printf '%s,%s,%s,%s,%s\n' "$name" "$status" "$ms" "$size" "$url"
done
