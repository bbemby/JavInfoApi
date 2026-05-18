package main

import (
	"html"
	"regexp"
	"strings"
)

var (
	summaryScriptStyleRe = regexp.MustCompile(`(?is)<\s*(script|style)\b[^>]*>.*?<\s*/\s*(script|style)\s*>`)
	summaryBreakRe       = regexp.MustCompile(`(?i)<\s*br\s*/?\s*>`)
	summaryBlockCloseRe  = regexp.MustCompile(`(?i)<\s*/\s*(p|div|section|article|li|tr|h[1-6])\s*>`)
	summaryBlockOpenRe   = regexp.MustCompile(`(?i)<\s*(p|div|section|article|ul|ol|li|tr|td|th|h[1-6])(?:\s+[^>]*)?>`)
	summaryTagRe         = regexp.MustCompile(`(?is)<\s*/?\s*[a-z][^>]*>|<!--.*?-->|<![^>]*>`)
)

func cleanPlainSummaryText(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = html.UnescapeString(value)
	value = strings.ReplaceAll(value, "\u00a0", " ")
	value = summaryScriptStyleRe.ReplaceAllString(value, " ")
	value = summaryBreakRe.ReplaceAllString(value, "\n")
	value = summaryBlockCloseRe.ReplaceAllString(value, "\n")
	value = summaryBlockOpenRe.ReplaceAllString(value, " ")
	value = summaryTagRe.ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	value = strings.ReplaceAll(value, "\u00a0", " ")
	return normalizeSummaryWhitespace(value)
}

func normalizeSummaryWhitespace(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	lines := strings.Split(value, "\n")
	out := make([]string, 0, len(lines))
	lastBlank := true
	for _, line := range lines {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			if !lastBlank {
				out = append(out, "")
				lastBlank = true
			}
			continue
		}
		out = append(out, line)
		lastBlank = false
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}
