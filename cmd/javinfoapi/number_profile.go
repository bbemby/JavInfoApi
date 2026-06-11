package main

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

type MovieNumberFamily string

const (
	MovieNumberFamilyCensoredJP   MovieNumberFamily = "censored_jp"
	MovieNumberFamilyDMMPadded    MovieNumberFamily = "dmm_padded"
	MovieNumberFamilyAmateurSuren MovieNumberFamily = "amateur_suren"
	MovieNumberFamilyFC2          MovieNumberFamily = "fc2"
	MovieNumberFamilyUncensored   MovieNumberFamily = "uncensored"
	MovieNumberFamilyDomestic     MovieNumberFamily = "domestic"
	MovieNumberFamilyWesternDate  MovieNumberFamily = "western_date"
	MovieNumberFamilyUnknown      MovieNumberFamily = "unknown"
)

type NumberAliasScope string

const (
	NumberAliasScopeGlobal   NumberAliasScope = "global"
	NumberAliasScopeProvider NumberAliasScope = "provider"
)

type NumberAliasStrength string

const (
	NumberAliasStrengthCanonical NumberAliasStrength = "canonical"
	NumberAliasStrengthStrong    NumberAliasStrength = "strong"
	NumberAliasStrengthWeak      NumberAliasStrength = "weak"
)

type NumberAlias struct {
	Value      string
	Normalized string
	Scope      NumberAliasScope
	Source     string
	Weight     int
	Strength   NumberAliasStrength
}

type MovieNumberProfile struct {
	RawNumber       string
	DisplayNumber   string
	CanonicalNumber string
	Family          MovieNumberFamily
	Aliases         []NumberAlias
}

var (
	uncensoredNumberPrefixes = []string{
		"HEYZO",
		"HEYDOUGA",
		"1PONDO",
		"1PON",
		"CARIB",
		"CARIBBEANCOM",
		"PACOPACOMAMA",
		"PACO",
		"TOKYOHOT",
		"TOKYO",
		"C0930",
		"H0930",
		"H4610",
	}
	amateurSurenPrefixes = []string{
		"SIRO",
		"LUXU",
		"MAAN",
		"SCUTE",
		"ARA",
		"GANA",
	}

	profileLetterNumberRegex       = regexp.MustCompile(`^([A-Z]+)([0-9]+)$`)
	profileNumberLetterNumberRegex = regexp.MustCompile(`^([0-9]+)([A-Z]+)([0-9]+)$`)
	profileFC2Regex                = regexp.MustCompile(`(?i)\bFC2(?:[-_\s]*PPV)?[-_\s]*([0-9]{3,})\b`)
	profileWesternDateRegex        = regexp.MustCompile(`(?i)(?:^|[._\s-])(?:19|20)?[0-9]{2}[._\s-][0-9]{2}[._\s-][0-9]{2}(?:$|[._\s-])`)
	profileDomesticRegex           = regexp.MustCompile(`^(?:MD|MD[A-Z]+|MKY|MKY[A-Z]+|KISS|MSD)[A-Z]*[0-9]+$`)
	profileUncensoredRegex         = prefixedNumberRegex(uncensoredNumberPrefixes, `[0-9A-Z]+`)
	profileAmateurSurenRegex       = prefixedNumberRegex(amateurSurenPrefixes, `[0-9]+`)
)

func prefixedNumberRegex(prefixes []string, suffix string) *regexp.Regexp {
	parts := make([]string, 0, len(prefixes))
	for _, prefix := range prefixes {
		prefix = strings.TrimSpace(prefix)
		if prefix == "" {
			continue
		}
		parts = append(parts, regexp.QuoteMeta(prefix))
	}
	return regexp.MustCompile(`^(?:` + strings.Join(parts, "|") + `)` + suffix + `$`)
}

func BuildMovieNumberProfile(raw string, source string) MovieNumberProfile {
	source = normalizeSourceName(source)
	original := strings.TrimSpace(raw)
	identity := movieNumberIdentity(original)
	if source == fanzaSourceName {
		if parsed := fanzaParseNumber(identity); normalizeMovieAliasValue(parsed) != "" {
			identity = parsed
		}
	}

	normalized := normalizeMovieAliasValue(identity)
	family := classifyMovieNumberFamily(identity, normalized, source)
	canonical := canonicalMovieNumber(identity, normalized, family)
	display := displayMovieNumber(identity, canonical, family)

	profile := MovieNumberProfile{
		RawNumber:       original,
		DisplayNumber:   display,
		CanonicalNumber: canonical,
		Family:          family,
	}

	builder := newNumberAliasBuilder(source)
	builder.add(canonical, NumberAliasScopeGlobal, "", 100, NumberAliasStrengthCanonical)
	builder.add(display, NumberAliasScopeGlobal, "", 95, NumberAliasStrengthStrong)
	builder.add(normalized, NumberAliasScopeGlobal, "", 90, NumberAliasStrengthStrong)
	builder.add(normalizeMovieNumber(identity), NumberAliasScopeGlobal, "", 90, NumberAliasStrengthStrong)

	switch family {
	case MovieNumberFamilyFC2:
		if digits := fc2Digits(identity, normalized); digits != "" {
			builder.add("FC2-PPV-"+digits, NumberAliasScopeGlobal, "", 100, NumberAliasStrengthStrong)
			builder.add("FC2PPV"+digits, NumberAliasScopeGlobal, "", 100, NumberAliasStrengthStrong)
			builder.add("FC2-"+digits, NumberAliasScopeGlobal, "", 85, NumberAliasStrengthStrong)
			builder.add("FC2"+digits, NumberAliasScopeGlobal, "", 85, NumberAliasStrengthStrong)
		}
	case MovieNumberFamilyAmateurSuren:
		addAmateurAliases(builder, canonical, source)
	case MovieNumberFamilyCensoredJP, MovieNumberFamilyDMMPadded:
		addCensoredJPAliases(builder, canonical, source)
	case MovieNumberFamilyDomestic, MovieNumberFamilyUncensored:
		builder.add(displayDVDID(canonical), NumberAliasScopeGlobal, "", 85, NumberAliasStrengthStrong)
	case MovieNumberFamilyWesternDate:
		builder.add(strings.ReplaceAll(strings.ReplaceAll(identity, ".", "-"), "_", "-"), NumberAliasScopeGlobal, "", 70, NumberAliasStrengthWeak)
	}

	profile.Aliases = builder.aliases
	return profile
}

func movieNumberIdentity(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if idx := strings.LastIndex(raw, ":"); idx >= 0 && idx+1 < len(raw) {
		raw = raw[idx+1:]
	}
	return strings.TrimSpace(raw)
}

func normalizeMovieAliasValue(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if idx := strings.LastIndex(raw, ":"); idx >= 0 && idx+1 < len(raw) {
		raw = raw[idx+1:]
	}
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsDigit(r) || unicode.IsLetter(r) {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

func classifyMovieNumberFamily(identity string, normalized string, source string) MovieNumberFamily {
	trimmed := strings.TrimSpace(identity)
	if trimmed == "" || normalized == "" {
		return MovieNumberFamilyUnknown
	}
	if strings.HasPrefix(normalized, "FC2PPV") || regexp.MustCompile(`^FC2[0-9]+$`).MatchString(normalized) || profileFC2Regex.MatchString(trimmed) {
		return MovieNumberFamilyFC2
	}
	if profileWesternDateRegex.MatchString(trimmed) && strings.Count(trimmed, ".") >= 2 {
		return MovieNumberFamilyWesternDate
	}
	if strings.Contains(trimmed, "麻豆") || strings.Contains(trimmed, "国产") || strings.Contains(trimmed, "國產") || profileDomesticRegex.MatchString(normalized) {
		return MovieNumberFamilyDomestic
	}
	if profileUncensoredRegex.MatchString(normalized) {
		return MovieNumberFamilyUncensored
	}
	if profileNumberLetterNumberRegex.MatchString(normalized) {
		return MovieNumberFamilyAmateurSuren
	}
	if (source == mgstageSourceName || source == localFileSourceName) && profileAmateurSurenRegex.MatchString(normalized) {
		return MovieNumberFamilyAmateurSuren
	}
	matches := profileLetterNumberRegex.FindStringSubmatch(normalized)
	if len(matches) == 3 {
		if source == fanzaSourceName || strings.HasPrefix(matches[2], "0") {
			return MovieNumberFamilyDMMPadded
		}
		return MovieNumberFamilyCensoredJP
	}
	return MovieNumberFamilyUnknown
}

func canonicalMovieNumber(identity string, normalized string, family MovieNumberFamily) string {
	if normalized == "" {
		return ""
	}
	switch family {
	case MovieNumberFamilyFC2:
		if digits := fc2Digits(identity, normalized); digits != "" {
			return "FC2PPV" + digits
		}
	case MovieNumberFamilyCensoredJP, MovieNumberFamilyDMMPadded:
		if matches := profileLetterNumberRegex.FindStringSubmatch(normalized); len(matches) == 3 {
			return matches[1] + trimNumberPadding(matches[2])
		}
	}
	return normalized
}

func displayMovieNumber(identity string, canonical string, family MovieNumberFamily) string {
	switch family {
	case MovieNumberFamilyFC2:
		if digits := fc2Digits(identity, canonical); digits != "" {
			return "FC2-PPV-" + digits
		}
	case MovieNumberFamilyCensoredJP, MovieNumberFamilyDMMPadded:
		return displayDVDID(canonical)
	}
	if display := displayDVDID(identity); display != "" {
		return display
	}
	return canonical
}

func fc2Digits(identity string, normalized string) string {
	if matches := profileFC2Regex.FindStringSubmatch(identity); len(matches) == 2 {
		return trimNumberPadding(matches[1])
	}
	normalized = normalizeMovieAliasValue(normalized)
	for _, prefix := range []string{"FC2PPV", "FC2"} {
		if strings.HasPrefix(normalized, prefix) {
			digits := normalized[len(prefix):]
			if digits != "" && regexp.MustCompile(`^[0-9]+$`).MatchString(digits) {
				return trimNumberPadding(digits)
			}
		}
	}
	return ""
}

func trimNumberPadding(digits string) string {
	digits = strings.TrimSpace(digits)
	if digits == "" {
		return ""
	}
	trimmed := strings.TrimLeft(digits, "0")
	if trimmed == "" {
		return "0"
	}
	return trimmed
}

func addCensoredJPAliases(builder *numberAliasBuilder, canonical string, source string) {
	matches := profileLetterNumberRegex.FindStringSubmatch(normalizeMovieAliasValue(canonical))
	if len(matches) != 3 {
		return
	}
	prefix := matches[1]
	digits := trimNumberPadding(matches[2])
	builder.add(prefix+"-"+digits, NumberAliasScopeGlobal, "", 95, NumberAliasStrengthStrong)
	builder.add(prefix+digits, NumberAliasScopeGlobal, "", 95, NumberAliasStrengthStrong)
	for _, width := range []int{3, 4, 5} {
		if len(digits) >= width {
			continue
		}
		padded := strings.Repeat("0", width-len(digits)) + digits
		builder.add(prefix+"-"+padded, NumberAliasScopeGlobal, "", 90, NumberAliasStrengthStrong)
		builder.add(prefix+padded, NumberAliasScopeGlobal, "", 90, NumberAliasStrengthStrong)
		builder.add(strings.ToLower(prefix+padded), NumberAliasScopeProvider, fanzaSourceName, 60, NumberAliasStrengthWeak)
	}
	if source == fanzaSourceName {
		builder.add(strings.ToLower(prefix+fmt.Sprintf("%05s", digits)), NumberAliasScopeProvider, fanzaSourceName, 70, NumberAliasStrengthWeak)
	}
}

func addAmateurAliases(builder *numberAliasBuilder, canonical string, source string) {
	normalized := normalizeMovieAliasValue(canonical)
	if matches := profileNumberLetterNumberRegex.FindStringSubmatch(normalized); len(matches) == 4 {
		sitePrefix, label, digits := matches[1], matches[2], matches[3]
		builder.add(sitePrefix+label+"-"+digits, NumberAliasScopeGlobal, "", 95, NumberAliasStrengthStrong)
		builder.add(sitePrefix+label+digits, NumberAliasScopeGlobal, "", 95, NumberAliasStrengthStrong)
		builder.add(label+"-"+digits, NumberAliasScopeProvider, mgstageSourceName, 65, NumberAliasStrengthWeak)
		builder.add(label+digits, NumberAliasScopeProvider, mgstageSourceName, 65, NumberAliasStrengthWeak)
		return
	}
	if matches := profileLetterNumberRegex.FindStringSubmatch(normalized); len(matches) == 3 {
		label, digits := matches[1], matches[2]
		builder.add(label+"-"+digits, NumberAliasScopeGlobal, "", 90, NumberAliasStrengthStrong)
		builder.add(label+digits, NumberAliasScopeGlobal, "", 90, NumberAliasStrengthStrong)
		if source == mgstageSourceName {
			builder.add(label+"-"+digits, NumberAliasScopeProvider, mgstageSourceName, 70, NumberAliasStrengthWeak)
		}
	}
}

type numberAliasBuilder struct {
	source  string
	aliases []NumberAlias
	seen    map[string]struct{}
}

func newNumberAliasBuilder(source string) *numberAliasBuilder {
	return &numberAliasBuilder{
		source: source,
		seen:   map[string]struct{}{},
	}
}

func (b *numberAliasBuilder) add(value string, scope NumberAliasScope, source string, weight int, strength NumberAliasStrength) {
	value = strings.TrimSpace(value)
	normalized := normalizeMovieAliasValue(value)
	if normalized == "" {
		return
	}
	source = normalizeSourceName(source)
	if source == "" && scope == NumberAliasScopeProvider {
		source = b.source
	}
	key := string(scope) + "|" + source + "|" + normalized
	if _, ok := b.seen[key]; ok {
		return
	}
	b.seen[key] = struct{}{}
	b.aliases = append(b.aliases, NumberAlias{
		Value:      value,
		Normalized: normalized,
		Scope:      scope,
		Source:     source,
		Weight:     weight,
		Strength:   strength,
	})
}
