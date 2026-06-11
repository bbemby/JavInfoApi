package main

import (
	"path/filepath"
	"regexp"
	"strings"
)

const localFileSourceName = "local_file"

const (
	MovieVariantTagChineseSubtitles = "中文字幕"
	MovieVariantTagUncensored       = "无码"
	MovieVariantTagLeak             = "流出"
	MovieVariantTagHack             = "破解"
)

type MovieNumberExtraction struct {
	RawInput    string
	Extracted   string
	FamilyHint  MovieNumberFamily
	VariantTags []string
	PartNumber  int
	Special     bool
	Confidence  float64
}

var (
	fileTokenFC2Regex         = regexp.MustCompile(`(?i)\bFC2(?:[-_\s]*PPV)?[-_\s]*([0-9]{5,8})(?:[-_](\d{1,2}))?`)
	fileTokenHeydougaRegex    = regexp.MustCompile(`(?i)\bHEYDOUGA[-_]?([0-9]{4})[-_]([0-9]{3,4})`)
	fileTokenDateSerialRegex  = regexp.MustCompile(`(?i)\b(CARIBPR|CARIB|1PONDO|1PON|10MU)[-_]([0-9]{6})[-_]([0-9]{3})`)
	fileTokenWesternDateRegex = regexp.MustCompile(`(?i)\bX[-_]?ART[._-]([0-9]{2})[._-]([0-9]{2})[._-]([0-9]{2})\b`)
	fileTokenHeyzoRegex       = regexp.MustCompile(`(?i)\bHEYZO[-_]?([0-9]{4})`)
	fileTokenGeneralRegex     = regexp.MustCompile(`(?i)\b([A-Z]{2,8})[-_]?([0-9]{3,5})(?:[-_](\d{1,2}))?`)
	fileTokenPartSuffixRegex  = regexp.MustCompile(`(?i)(?:[-_](?:CD)?([0-9]{1,2}))$`)
	fileTokenDomainPrefix     = regexp.MustCompile(`(?i)^\w+\.(?:cc|com|net|me|club|jp|tv|xyz|biz|wiki|info|tw|us|de)@`)
	fileTokenSpecialRegex     = regexp.MustCompile(`(?i)(?:^|[-_])SP(?:[-_]|$)`)
	fileTokenChineseSubRegex  = regexp.MustCompile(`(?i)(中文|字幕|(?:^|[-_./])(?:C|CHS|CHT|UC)(?:$|[-_./])|[0-9]+CH(?:$|[-_./]))`)
	fileTokenLeakRegex        = regexp.MustCompile(`(?i)(流出|(?:^|[-_./])LEAK(?:$|[-_./]))`)
	fileTokenHackRegex        = regexp.MustCompile(`(?i)(破解|(?:^|[-_./])HACK(?:$|[-_./]))`)
	fileTokenUncensoredRegex  = regexp.MustCompile(`(?i)(无码|(?:^|[-_./])UNCENSORED(?:$|[-_./]))`)
)

func ExtractMovieNumberFromFilename(rawPath string) MovieNumberExtraction {
	rawPath = strings.TrimSpace(rawPath)
	extraction := MovieNumberExtraction{
		RawInput:    rawPath,
		VariantTags: movieVariantTagsFromPath(rawPath),
		Special:     fileTokenSpecialRegex.MatchString(rawPath),
		Confidence:  0,
	}
	if rawPath == "" {
		return extraction
	}

	for _, candidate := range movieNumberFilenameCandidates(rawPath) {
		if candidate == "" {
			continue
		}
		if extracted, part, ok := extractMovieNumberToken(candidate); ok {
			extraction.Extracted = extracted
			extraction.PartNumber = part
			extraction.Confidence = 0.950
			profile := BuildMovieNumberProfile(extracted, localFileSourceName)
			extraction.FamilyHint = profile.Family
			if profile.Family == MovieNumberFamilyUncensored {
				extraction.VariantTags = appendUniqueString(extraction.VariantTags, MovieVariantTagUncensored)
			}
			return extraction
		}
	}
	return extraction
}

func movieNumberFilenameCandidates(rawPath string) []string {
	base := strings.TrimSuffix(filepath.Base(rawPath), filepath.Ext(rawPath))
	parent := filepath.Base(filepath.Dir(rawPath))
	candidates := []string{base, parent}
	for i := range candidates {
		candidates[i] = cleanMovieNumberFilenameCandidate(candidates[i])
	}
	return candidates
}

func cleanMovieNumberFilenameCandidate(value string) string {
	value = strings.TrimSpace(value)
	value = fileTokenDomainPrefix.ReplaceAllString(value, "")
	value = regexp.MustCompile(`\[[^\]]*\]`).ReplaceAllString(value, " ")
	value = regexp.MustCompile(`(?i)(?:^|[-_])(FHD|HD|SD|1080P|720P|4K|X264|X265)(?:$|[-_])`).ReplaceAllString(value, "-")
	value = strings.Trim(value, "-_ .")
	return value
}

func extractMovieNumberToken(value string) (string, int, bool) {
	if matches := fileTokenFC2Regex.FindStringSubmatch(value); len(matches) >= 2 {
		return "FC2-PPV-" + trimNumberPadding(matches[1]), atoiDefault(matches[2], 0), true
	}
	if matches := fileTokenHeydougaRegex.FindStringSubmatch(value); len(matches) == 3 {
		return "HEYDOUGA-" + matches[1] + "-" + matches[2], 0, true
	}
	if matches := fileTokenDateSerialRegex.FindStringSubmatch(value); len(matches) == 4 {
		return strings.ToUpper(matches[1]) + "-" + matches[2] + "-" + matches[3], 0, true
	}
	if matches := fileTokenWesternDateRegex.FindStringSubmatch(value); len(matches) == 4 {
		return "X-ART." + matches[1] + "." + matches[2] + "." + matches[3], 0, true
	}
	if matches := fileTokenHeyzoRegex.FindStringSubmatch(value); len(matches) == 2 {
		return "HEYZO-" + matches[1], 0, true
	}
	if matches := fileTokenGeneralRegex.FindStringSubmatch(value); len(matches) >= 3 {
		part := atoiDefault(matches[3], 0)
		return strings.ToUpper(matches[1]) + "-" + matches[2], part, true
	}
	return "", 0, false
}

func movieVariantTagsFromPath(rawPath string) []string {
	tags := []string{}
	if fileTokenChineseSubRegex.MatchString(rawPath) {
		tags = appendUniqueString(tags, MovieVariantTagChineseSubtitles)
	}
	if fileTokenUncensoredRegex.MatchString(rawPath) {
		tags = appendUniqueString(tags, MovieVariantTagUncensored)
	}
	if fileTokenLeakRegex.MatchString(rawPath) {
		tags = appendUniqueString(tags, MovieVariantTagLeak)
	}
	if fileTokenHackRegex.MatchString(rawPath) {
		tags = appendUniqueString(tags, MovieVariantTagHack)
	}
	return tags
}

func appendUniqueString(items []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return items
	}
	for _, item := range items {
		if item == value {
			return items
		}
	}
	return append(items, value)
}

func atoiDefault(raw string, fallback int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	value := 0
	for _, r := range raw {
		if r < '0' || r > '9' {
			return fallback
		}
		value = value*10 + int(r-'0')
	}
	return value
}

func stripMoviePartSuffix(raw string) (string, int) {
	matches := fileTokenPartSuffixRegex.FindStringSubmatch(raw)
	if len(matches) != 2 {
		return raw, 0
	}
	part := atoiDefault(matches[1], 0)
	if part <= 0 {
		return raw, 0
	}
	return strings.TrimSpace(raw[:len(raw)-len(matches[0])]), part
}
