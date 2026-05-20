#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${BASE_URL:-http://localhost:18080}"
PAGE_SIZE="${PAGE_SIZE:-20}"
DVD_ID="${DVD_ID:-ABC-123}"
CONTENT_ID="${CONTENT_ID:-${DVD_ID}}"
ACTRESS_ID="${ACTRESS_ID:-1}"
CATEGORY_ID="${CATEGORY_ID:-4025}"
YEAR="${YEAR:-2020}"
MAX_COMPLETENESS="${MAX_COMPLETENESS:-60}"

declare -a REQUESTS=(
  "health|/health"
  "status|/api/v1/status"
  "videos_list_no_total|/api/v1/videos?include_total=0&page_size=${PAGE_SIZE}"
  "video_detail_related_joins|/api/v1/videos/${CONTENT_ID}"
  "dvd_lookup_no_total|/api/v1/videos/search?dvd_id=${DVD_ID}&include_total=0&page_size=${PAGE_SIZE}"
  "actress_filter_no_total|/api/v1/videos/search?actress_id=${ACTRESS_ID}&include_total=0&page_size=${PAGE_SIZE}"
  "category_filter_no_total|/api/v1/videos/search?category_id=${CATEGORY_ID}&include_total=0&page_size=${PAGE_SIZE}"
  "actress_videos_no_total|/api/v1/actresses/${ACTRESS_ID}/videos?include_total=0&page_size=${PAGE_SIZE}"
  "labels_list_no_total|/api/v1/labels?include_total=0&page_size=${PAGE_SIZE}"
  "combined_search_actress_category_year_no_total|/api/v1/videos/search?actress_id=${ACTRESS_ID}&category_id=${CATEGORY_ID}&year=${YEAR}&include_total=0&page_size=${PAGE_SIZE}"
  "supplement_movies_no_total|/api/v1/supplement/movies?include_total=0&page_size=${PAGE_SIZE}"
  "supplement_movies_missing_cover_runtime_max_completeness|/api/v1/supplement/movies?missing_cover=1&missing_runtime=1&max_completeness=${MAX_COMPLETENESS}&page_size=${PAGE_SIZE}"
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
