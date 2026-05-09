package main

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	fc2PPVDisplayRegex  = regexp.MustCompile(`^FC2-?PPV-?([0-9]+)$`)
	dvdDisplayRegex     = regexp.MustCompile(`^([A-Z]+)-?([0-9].*)$`)
	multiHyphenRegex    = regexp.MustCompile(`-+`)
	sourcePrefixCutsets = []string{":"}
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

func displayDVDID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, sep := range sourcePrefixCutsets {
		if idx := strings.LastIndex(raw, sep); idx >= 0 && idx+1 < len(raw) {
			raw = raw[idx+1:]
		}
	}
	raw = strings.ToUpper(strings.TrimSpace(raw))
	raw = strings.ReplaceAll(raw, "_", "-")
	raw = multiHyphenRegex.ReplaceAllString(raw, "-")
	raw = strings.Trim(raw, "-")
	if raw == "" {
		return ""
	}
	if matches := fc2PPVDisplayRegex.FindStringSubmatch(raw); len(matches) == 2 {
		return "FC2-PPV-" + matches[1]
	}
	if matches := dvdDisplayRegex.FindStringSubmatch(raw); len(matches) == 3 {
		return matches[1] + "-" + matches[2]
	}
	return raw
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
