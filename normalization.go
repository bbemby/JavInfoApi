package main

import (
	"strings"
	"unicode"
)

func normalizeMovieNumber(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if idx := strings.LastIndex(raw, ":"); idx >= 0 && idx+1 < len(raw) {
		raw = raw[idx+1:]
	}

	var b strings.Builder
	for _, r := range raw {
		if unicode.IsSpace(r) || r == '-' || r == '_' {
			continue
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String()
}

func avbaseMovieIdentity(prefix, workID string) (sourceMovieID string, rawNumber string, normalizedNumber string) {
	rawNumber = strings.TrimSpace(workID)
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		sourceMovieID = rawNumber
	} else {
		sourceMovieID = prefix + ":" + rawNumber
	}
	return sourceMovieID, rawNumber, normalizeMovieNumber(rawNumber)
}
