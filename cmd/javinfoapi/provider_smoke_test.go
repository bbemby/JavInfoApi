package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestProviderSmokeFromEnv(t *testing.T) {
	if os.Getenv("JAVINFO_PROVIDER_SMOKE") != "1" {
		t.Skip("set JAVINFO_PROVIDER_SMOKE=1 to run live provider smoke checks")
	}
	if proxy := firstNonEmpty(os.Getenv("JAVINFO_SOURCE_PROXY_URL"), os.Getenv("SOURCE_PROXY_URL")); proxy != "" {
		setSourceProxyURL(proxy)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	reports := runProviderSmoke(ctx, defaultProviderSmokeSamples())
	encoded, err := json.MarshalIndent(reports, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("provider smoke report:\n%s", encoded)

	failed := []ProviderSmokeReport{}
	for _, report := range reports {
		if !report.OK {
			failed = append(failed, report)
		}
	}
	if len(failed) > 0 && os.Getenv("JAVINFO_PROVIDER_SMOKE_ALLOW_FAILURE") != "1" {
		t.Fatalf("%d provider smoke sample(s) failed; set JAVINFO_PROVIDER_SMOKE_ALLOW_FAILURE=1 to collect report without failing", len(failed))
	}
}

func TestScoreMovieDetailFlagsDefaultPages(t *testing.T) {
	quality := scoreMovieDetail(MovieDetail{
		Title:         "コンテンツマーケット",
		DisplayNumber: "FC2-PPV-1234567",
		CoverURL:      "https://adult.contents.fc2.com/sub_top.php?m=image",
	})
	if quality.Score != 3 {
		t.Fatalf("quality score = %d, want 3", quality.Score)
	}
	if quality.MaxScore != 8 {
		t.Fatalf("quality max score = %d, want 8", quality.MaxScore)
	}
	if len(quality.Warnings) != 2 || quality.Warnings[0] != "default_title" || quality.Warnings[1] != "default_image" {
		t.Fatalf("warnings = %+v, want default title/image", quality.Warnings)
	}
}

func TestScoreMovieDetailFlagsIdentityWarnings(t *testing.T) {
	tests := []struct {
		name    string
		detail  MovieDetail
		warning string
	}{
		{
			name: "unknown number family",
			detail: MovieDetail{
				Source:    fanzaSourceName,
				RawNumber: "not-a-number",
			},
			warning: "identity_unknown",
		},
		{
			name: "fc2 source id is not native digits",
			detail: MovieDetail{
				Source:        fc2SourceName,
				SourceMovieID: "FC2-PPV-1234567",
				RawNumber:     "FC2-PPV-1234567",
			},
			warning: "fc2_source_movie_id_not_digits",
		},
		{
			name: "javlibrary provider id leaked as number",
			detail: MovieDetail{
				Source:           javlibrarySourceName,
				SourceMovieID:    "javliabc123",
				RawNumber:        "javliabc123",
				DisplayNumber:    "JAVLIABC-123",
				NormalizedNumber: "JAVLIABC123",
			},
			warning: "provider_id_used_as_number",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			quality := scoreMovieDetail(tt.detail)
			if !hasStringItem(quality.Warnings, tt.warning) {
				t.Fatalf("warnings = %#v, want %q", quality.Warnings, tt.warning)
			}
		})
	}
}

func TestRunProviderSmokeSampleReturnsSummaryWithoutRawData(t *testing.T) {
	previousFactory := providerSmokeDetailProviderFactory
	providerSmokeDetailProviderFactory = func(source string) (DetailProvider, bool) {
		if normalizeSourceName(source) != fanzaSourceName {
			return nil, false
		}
		return fakeSmokeDetailProvider{detail: MovieDetail{
			Source:           fanzaSourceName,
			SourceMovieID:    "125umd1010",
			SourceURL:        "https://example.test/detail",
			DisplayNumber:    "UMD-1010",
			NormalizedNumber: "UMD1010",
			Title:            "sample title",
			RuntimeMins:      intPtr(120),
			MakerName:        "LEO",
			CategoryNames:    []string{"Drama"},
			CoverURL:         "https://example.test/cover.jpg",
			SampleImageURLs:  []string{"https://example.test/1.jpg", "https://example.test/2.jpg"},
			RawData:          json.RawMessage(`{"large":"payload"}`),
		}}, true
	}
	defer func() { providerSmokeDetailProviderFactory = previousFactory }()

	report := runProviderSmokeSample(context.Background(), ProviderSmokeSample{
		Name:          "fixture",
		Source:        fanzaSourceName,
		SourceMovieID: "125umd1010",
	})
	if !report.OK {
		t.Fatalf("smoke report should be ok: %+v", report)
	}
	if report.Detail.Title != "sample title" || report.Detail.SampleImageCount != 2 {
		t.Fatalf("detail summary = %+v", report.Detail)
	}
	if report.Detail.CanonicalNumber != "UMD1010" || report.Detail.NumberFamily != MovieNumberFamilyDMMPadded {
		t.Fatalf("identity summary = canonical %q family %q, want UMD1010/%s", report.Detail.CanonicalNumber, report.Detail.NumberFamily, MovieNumberFamilyDMMPadded)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) == "" || json.Valid(encoded) == false {
		t.Fatalf("encoded smoke report is invalid: %s", string(encoded))
	}
	if containsJSONKey(encoded, "raw_data") {
		t.Fatalf("smoke report should not expose raw_data: %s", string(encoded))
	}
}

type fakeSmokeDetailProvider struct {
	detail MovieDetail
}

func (p fakeSmokeDetailProvider) Source() string { return p.detail.Source }

func (p fakeSmokeDetailProvider) FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error) {
	return p.detail, nil
}

func containsJSONKey(raw []byte, key string) bool {
	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return false
	}
	_, ok := decoded[key]
	return ok
}
