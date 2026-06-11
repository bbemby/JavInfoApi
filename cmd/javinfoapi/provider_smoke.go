package main

import (
	"context"
	"strings"
	"time"
)

type ProviderSmokeSample struct {
	Name          string `json:"name,omitempty"`
	Source        string `json:"source"`
	SourceMovieID string `json:"source_movie_id"`
}

type ProviderSmokeRequest struct {
	Source         string                `json:"source,omitempty"`
	SourceMovieID  string                `json:"source_movie_id,omitempty"`
	Name           string                `json:"name,omitempty"`
	Samples        []ProviderSmokeSample `json:"samples,omitempty"`
	TimeoutSeconds int                   `json:"timeout_seconds,omitempty"`
}

type ProviderSmokeResponse struct {
	GeneratedAt time.Time             `json:"generated_at"`
	Total       int                   `json:"total"`
	OK          int                   `json:"ok"`
	Failed      int                   `json:"failed"`
	Reports     []ProviderSmokeReport `json:"reports"`
}

type ProviderSmokeReport struct {
	Name          string                     `json:"name"`
	Source        string                     `json:"source"`
	SourceMovieID string                     `json:"source_movie_id"`
	OK            bool                       `json:"ok"`
	Error         string                     `json:"error,omitempty"`
	ErrorType     string                     `json:"error_type,omitempty"`
	DurationMS    int64                      `json:"duration_ms"`
	Quality       DetailQuality              `json:"quality"`
	Detail        ProviderSmokeDetailSummary `json:"detail,omitempty"`
}

type DetailQuality struct {
	Score    int      `json:"score"`
	MaxScore int      `json:"max_score"`
	Present  []string `json:"present"`
	Missing  []string `json:"missing"`
	Warnings []string `json:"warnings"`
}

type ProviderSmokeDetailSummary struct {
	Title            string            `json:"title,omitempty"`
	CanonicalNumber  string            `json:"canonical_number,omitempty"`
	NumberFamily     MovieNumberFamily `json:"number_family,omitempty"`
	DisplayNumber    string            `json:"display_number,omitempty"`
	NormalizedNumber string            `json:"normalized_number,omitempty"`
	SourceURL        string            `json:"source_url,omitempty"`
	ReleaseDate      string            `json:"release_date,omitempty"`
	RuntimeMins      *int              `json:"runtime_mins,omitempty"`
	MakerName        string            `json:"maker_name,omitempty"`
	LabelName        string            `json:"label_name,omitempty"`
	SeriesName       string            `json:"series_name,omitempty"`
	CategoryNames    []string          `json:"category_names,omitempty"`
	ActorNames       []string          `json:"actor_names,omitempty"`
	CoverURL         string            `json:"cover_url,omitempty"`
	CoverThumbURL    string            `json:"cover_thumb_url,omitempty"`
	SampleImageCount int               `json:"sample_image_count"`
	SampleMovieURL   string            `json:"sample_movie_url,omitempty"`
}

type providerSmokeDetailProviderFactoryFunc func(string) (DetailProvider, bool)

var providerSmokeDetailProviderFactory = newDetailProvider

func defaultProviderSmokeSamples() []ProviderSmokeSample {
	return []ProviderSmokeSample{
		{Name: "fanza leo private-work", Source: fanzaSourceName, SourceMovieID: "125umd1010"},
		{Name: "jav321 s1 vr", Source: jav321SourceName, SourceMovieID: "SIVR-397"},
		{Name: "fc2 sample a", Source: fc2SourceName, SourceMovieID: "fc2-ppv-4897640"},
		{Name: "fc2 sample b", Source: fc2SourceName, SourceMovieID: "fc2-ppv-4899130"},
	}
}

func runProviderSmoke(ctx context.Context, samples []ProviderSmokeSample) []ProviderSmokeReport {
	reports := make([]ProviderSmokeReport, 0, len(samples))
	for _, sample := range samples {
		reports = append(reports, runProviderSmokeSample(ctx, sample))
	}
	return reports
}

func runProviderSmokeSample(ctx context.Context, sample ProviderSmokeSample) ProviderSmokeReport {
	start := time.Now()
	report := ProviderSmokeReport{
		Name:          sample.Name,
		Source:        normalizeSourceName(sample.Source),
		SourceMovieID: sample.SourceMovieID,
	}

	provider, ok := providerSmokeDetailProviderFactory(report.Source)
	if !ok {
		report.Error = "unsupported detail source: " + report.Source
		report.ErrorType = classifySupplementSourceError(errString(report.Error))
		report.DurationMS = time.Since(start).Milliseconds()
		return report
	}

	detail, err := provider.FetchMovieDetail(ctx, sample.SourceMovieID)
	report.DurationMS = time.Since(start).Milliseconds()
	if err != nil {
		report.Error = err.Error()
		report.ErrorType = classifySupplementSourceError(err)
		report.Quality = scoreMovieDetail(MovieDetail{Source: report.Source, SourceMovieID: sample.SourceMovieID})
		return report
	}
	if detail.Source == "" {
		detail.Source = provider.Source()
	}
	if detail.SourceMovieID == "" {
		detail.SourceMovieID = sample.SourceMovieID
	}
	report.Detail = summarizeProviderSmokeDetail(detail)
	report.Quality = scoreMovieDetail(detail)
	report.OK = report.Quality.Score >= 4 && len(report.Quality.Warnings) == 0
	return report
}

func scoreMovieDetail(detail MovieDetail) DetailQuality {
	fields := []struct {
		name    string
		present bool
	}{
		{name: "title", present: detail.Title != ""},
		{name: "number", present: detail.DisplayNumber != "" || detail.NormalizedNumber != "" || detail.RawNumber != ""},
		{name: "cover", present: detail.CoverURL != "" || detail.CoverThumbURL != ""},
		{name: "release_date", present: detail.ReleaseDate != nil},
		{name: "runtime", present: detail.RuntimeMins != nil},
		{name: "maker", present: detail.MakerName != "" || detail.LabelName != ""},
		{name: "categories", present: len(detail.CategoryNames) > 0},
		{name: "samples", present: len(detail.SampleImageURLs) > 0 || detail.SampleMovieURL != ""},
	}
	quality := DetailQuality{MaxScore: len(fields), Present: []string{}, Missing: []string{}, Warnings: detailQualityWarnings(detail)}
	for _, field := range fields {
		if field.present {
			quality.Present = append(quality.Present, field.name)
			quality.Score++
		} else {
			quality.Missing = append(quality.Missing, field.name)
		}
	}
	return quality
}

func summarizeProviderSmokeDetail(detail MovieDetail) ProviderSmokeDetailSummary {
	profile := movieDetailNumberProfile(detail)
	summary := ProviderSmokeDetailSummary{
		Title:            detail.Title,
		CanonicalNumber:  profile.CanonicalNumber,
		NumberFamily:     profile.Family,
		DisplayNumber:    detail.DisplayNumber,
		NormalizedNumber: detail.NormalizedNumber,
		SourceURL:        detail.SourceURL,
		RuntimeMins:      detail.RuntimeMins,
		MakerName:        detail.MakerName,
		LabelName:        detail.LabelName,
		SeriesName:       detail.SeriesName,
		CategoryNames:    detail.CategoryNames,
		ActorNames:       detail.ActorNames,
		CoverURL:         detail.CoverURL,
		CoverThumbURL:    detail.CoverThumbURL,
		SampleImageCount: len(detail.SampleImageURLs),
		SampleMovieURL:   detail.SampleMovieURL,
	}
	if detail.ReleaseDate != nil {
		summary.ReleaseDate = detail.ReleaseDate.Format("2006-01-02")
	}
	return summary
}

func detailQualityWarnings(detail MovieDetail) []string {
	warnings := []string{}
	if looksLikeDefaultTitle(detail.Title) {
		warnings = append(warnings, "default_title")
	}
	if looksLikeDefaultImage(detail.CoverURL) || looksLikeDefaultImage(detail.CoverThumbURL) {
		warnings = append(warnings, "default_image")
	}
	warnings = append(warnings, detailIdentityWarnings(detail)...)
	return warnings
}

func detailIdentityWarnings(detail MovieDetail) []string {
	warnings := []string{}
	profile := movieDetailNumberProfile(detail)
	if profile.CanonicalNumber == "" || profile.Family == MovieNumberFamilyUnknown {
		warnings = append(warnings, "identity_unknown")
	}
	source := normalizeSourceName(detail.Source)
	if source == fc2SourceName && strings.TrimSpace(detail.SourceMovieID) != "" && !isDigitsOnly(detail.SourceMovieID) {
		warnings = append(warnings, "fc2_source_movie_id_not_digits")
	}
	if source == javlibrarySourceName && javLibraryProviderIDUsedAsNumber(detail) {
		warnings = append(warnings, "provider_id_used_as_number")
	}
	return warnings
}

func javLibraryProviderIDUsedAsNumber(detail MovieDetail) bool {
	sourceMovieID := strings.TrimSpace(detail.SourceMovieID)
	if !strings.HasPrefix(strings.ToLower(sourceMovieID), "javli") {
		return false
	}
	sourceIDKey := normalizeMovieAliasValue(sourceMovieID)
	for _, value := range []string{detail.RawNumber, detail.DisplayNumber, detail.NormalizedNumber} {
		if normalizeMovieAliasValue(value) == sourceIDKey {
			return true
		}
	}
	return false
}

func isDigitsOnly(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func looksLikeDefaultTitle(title string) bool {
	switch title {
	case "", "コンテンツマーケット", "FC2コンテンツマーケット", "FC2 Content Market":
		return title != ""
	default:
		return false
	}
}

func looksLikeDefaultImage(raw string) bool {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return false
	}
	return strings.Contains(raw, "main_logo") ||
		strings.Contains(raw, "/logo") ||
		strings.Contains(raw, "sub_top.php") ||
		strings.Contains(raw, "noimage")
}

type errString string

func (e errString) Error() string { return string(e) }
