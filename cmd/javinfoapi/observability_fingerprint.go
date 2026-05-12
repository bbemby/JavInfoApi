package main

import (
	"net/url"
	"sort"
	"strings"
)

func sanitizeRawQuery(raw string) string {
	if raw == "" {
		return ""
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return "[invalid_query]"
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	sanitized := url.Values{}
	for _, key := range keys {
		if isSensitiveQueryKey(key) {
			sanitized[key] = []string{"[redacted]"}
			continue
		}
		sanitized[key] = values[key]
	}
	return sanitized.Encode()
}

func buildQueryFingerprint(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		normalized := strings.ToLower(key)
		if isSensitiveQueryKey(key) || isValueBearingQueryKey(normalized) {
			parts = append(parts, key+"=*")
			continue
		}
		copied := append([]string(nil), values[key]...)
		sort.Strings(copied)
		for i, value := range copied {
			copied[i] = fingerprintQueryValue(normalized, value)
		}
		parts = append(parts, key+"="+strings.Join(copied, "|"))
	}
	return strings.Join(parts, "&")
}

func isValueBearingQueryKey(key string) bool {
	switch key {
	case "q", "content_id", "dvd_id", "maker_name", "series_name", "actress_name", "category_name", "label_name", "cursor":
		return true
	default:
		return false
	}
}

func fingerprintQueryValue(key, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "empty"
	}
	switch key {
	case "include_total", "random":
		if parsed, ok := parseBoolFingerprint(value); ok {
			return parsed
		}
	case "page", "page_size":
		return value
	case "year", "year_from", "year_to", "runtime_min", "runtime_max", "maker_id", "series_id", "actress_id", "category_id", "label_id", "site_id":
		return "set"
	case "release_date_from", "release_date_to":
		return "date"
	case "sort_by":
		return fingerprintSortValue(value)
	case "service_code":
		return "set"
	}
	return "set"
}

func parseBoolFingerprint(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "t", "yes", "y", "on":
		return "true", true
	case "0", "false", "f", "no", "n", "off":
		return "false", true
	default:
		return "invalid", false
	}
}

func fingerprintSortValue(value string) string {
	parts, err := parseSortParts(value)
	if err != nil || len(parts) == 0 {
		return "invalid"
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		out = append(out, part.field+":"+strings.ToLower(part.dir))
	}
	return strings.Join(out, ",")
}

func isSensitiveQueryKey(key string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", "_"), ".", "_"))
	switch normalized {
	case "token", "access_token", "authorization", "auth", "password", "proxy_url", "supplement_admin_token", "x_supplement_admin_token":
		return true
	default:
		return strings.Contains(normalized, "secret") || strings.HasSuffix(normalized, "_token")
	}
}
