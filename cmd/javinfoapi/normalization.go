package main

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	fc2PPVDisplayRegex   = regexp.MustCompile(`^FC2-?PPV-?([0-9]+)$`)
	dvdDisplayRegex      = regexp.MustCompile(`^([0-9]*[A-Z]+)-?([0-9].*)$`)
	letterNumberKeyRegex = regexp.MustCompile(`^([A-Z]+)([0-9]+)$`)
	multiHyphenRegex     = regexp.MustCompile(`-+`)
	sourcePrefixCutsets  = []string{":"}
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

func r18ContentIDCandidates(raw string) []string {
	normalized := normalizeMovieNumber(raw)
	if normalized == "" {
		return nil
	}
	add := func(candidates []string, seen map[string]struct{}, candidate string) ([]string, map[string]struct{}) {
		candidate = strings.ToLower(strings.TrimSpace(candidate))
		if candidate == "" {
			return candidates, seen
		}
		if seen == nil {
			seen = make(map[string]struct{})
		}
		if _, ok := seen[candidate]; ok {
			return candidates, seen
		}
		seen[candidate] = struct{}{}
		return append(candidates, candidate), seen
	}

	var candidates []string
	var seen map[string]struct{}
	candidates, seen = add(candidates, seen, normalized)

	matches := letterNumberKeyRegex.FindStringSubmatch(normalized)
	if len(matches) != 3 || strings.HasPrefix(matches[1], "FC2PPV") {
		return candidates
	}
	prefix, digits := matches[1], matches[2]
	baseDigits := strings.TrimLeft(digits, "0")
	if baseDigits == "" {
		baseDigits = "0"
	}
	for _, width := range []int{3, 4, 5} {
		if len(baseDigits) >= width {
			candidates, seen = add(candidates, seen, prefix+baseDigits)
			continue
		}
		candidates, seen = add(candidates, seen, prefix+strings.Repeat("0", width-len(baseDigits))+baseDigits)
	}
	return candidates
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
