package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeSearchProvider struct {
	source   string
	keyword  string
	results  []MovieSearchCandidate
	err      error
	searched bool
}

func (p *fakeSearchProvider) Source() string { return p.source }

func (p *fakeSearchProvider) SearchMovie(ctx context.Context, keyword string) ([]MovieSearchCandidate, error) {
	p.keyword = keyword
	p.searched = true
	return p.results, p.err
}

type blockingDetailProvider struct {
	source string
	done   chan struct{}
}

func (p *blockingDetailProvider) Source() string { return p.source }

func (p *blockingDetailProvider) FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error) {
	select {
	case <-ctx.Done():
		if p.done != nil {
			close(p.done)
		}
		return MovieDetail{}, ctx.Err()
	case <-time.After(time.Second):
		return MovieDetail{SourceMovieID: sourceMovieID, RawNumber: sourceMovieID, FetchedAt: time.Now().UTC()}, nil
	}
}

func TestMovieDetailAllServiceEnrichMovieRunsDirectAndSearchProviders(t *testing.T) {
	avbaseProvider := &fakeDetailProvider{
		source: avbaseSourceName,
		detail: MovieDetail{
			SourceMovieID:    "leo:UMD-1010",
			RawNumber:        "UMD-1010",
			NormalizedNumber: "UMD1010",
			DisplayNumber:    "UMD-1010",
			Title:            "avbase detail",
			CoverURL:         "https://example.test/avbase.jpg",
			FetchedAt:        time.Now().UTC(),
		},
	}
	fanzaProvider := &fakeDetailProvider{
		source: fanzaSourceName,
		detail: MovieDetail{
			SourceMovieID:    "125umd1010",
			RawNumber:        "UMD-1010",
			NormalizedNumber: "UMD1010",
			DisplayNumber:    "UMD-1010",
			Title:            "fanza detail",
			CoverURL:         "https://example.test/fanza.jpg",
			FetchedAt:        time.Now().UTC(),
		},
	}
	searchProvider := &fakeSearchProvider{
		source: fanzaSourceName,
		results: []MovieSearchCandidate{
			{
				Source:           fanzaSourceName,
				SourceMovieID:    "125umd1010",
				RawNumber:        "UMD-1010",
				NormalizedNumber: "UMD1010",
				DisplayNumber:    "UMD-1010",
				Confidence:       0.95,
			},
		},
	}
	store := &fakeMovieDetailStore{}
	service := NewMovieDetailAllService(
		store,
		[]DetailProvider{avbaseProvider, fanzaProvider},
		[]SearchProvider{searchProvider},
	)

	result, err := service.EnrichMovie(context.Background(), "leo:UMD-1010")
	if err != nil {
		t.Fatalf("EnrichMovie returned error: %v", err)
	}

	if avbaseProvider.sourceMovieID != "leo:UMD-1010" {
		t.Fatalf("avbase sourceMovieID = %q", avbaseProvider.sourceMovieID)
	}
	if searchProvider.keyword != "UMD-1010" {
		t.Fatalf("search keyword = %q, want UMD-1010", searchProvider.keyword)
	}
	if fanzaProvider.sourceMovieID != "125umd1010" {
		t.Fatalf("fanza sourceMovieID = %q", fanzaProvider.sourceMovieID)
	}
	if result.Source != allSourceName || result.SourceMovieID != "leo:UMD-1010" || result.TotalFound != 2 {
		t.Fatalf("result summary = %+v", result)
	}
	if len(result.Details) != 2 || result.Details[0].Source != avbaseSourceName || result.Details[1].Source != fanzaSourceName {
		t.Fatalf("details = %+v", result.Details)
	}
	if result.ResolvedRefreshed != 2 {
		t.Fatalf("resolved refreshed = %d, want 2", result.ResolvedRefreshed)
	}
}

func TestMovieDetailAllServiceTimesOutSlowProviderWithoutFailingFastProvider(t *testing.T) {
	fastProvider := &fakeDetailProvider{
		source: fanzaSourceName,
		detail: MovieDetail{
			SourceMovieID:    "125umd1010",
			RawNumber:        "UMD-1010",
			NormalizedNumber: "UMD1010",
			DisplayNumber:    "UMD-1010",
			Title:            "fast detail",
			CoverURL:         "https://example.test/fanza.jpg",
			FetchedAt:        time.Now().UTC(),
		},
	}
	slowDone := make(chan struct{})
	slowProvider := &blockingDetailProvider{source: javlibrarySourceName, done: slowDone}
	service := NewMovieDetailAllService(
		&fakeMovieDetailStore{},
		[]DetailProvider{fastProvider, slowProvider},
		nil,
	)
	service.providerTimeout = 10 * time.Millisecond

	started := time.Now()
	result, err := service.EnrichMovie(context.Background(), "UMD-1010")
	// A fast provider succeeding means the job succeeds; the slow/timed-out
	// provider is recorded as a partial failure (warning), not a job failure.
	if err != nil {
		t.Fatalf("EnrichMovie error = %v, want success when fast provider enriched", err)
	}
	if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
		t.Fatalf("EnrichMovie took %s, want slow provider isolated", elapsed)
	}
	select {
	case <-slowDone:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("slow provider context was not cancelled")
	}
	if result.TotalFound != 1 || result.ProviderStatus[fanzaSourceName] != "succeeded" {
		t.Fatalf("result = %+v, want fast provider success", result)
	}
	if result.ProviderStatus[javlibrarySourceName] != "failed" {
		t.Fatalf("provider status = %+v, want javlibrary failed", result.ProviderStatus)
	}
	if result.Errors[javlibrarySourceName] == "" {
		t.Fatalf("errors = %+v, want javlibrary timeout error", result.Errors)
	}
}

func TestMovieDetailAllServiceDefaultTimeoutAllowsProxyBackedSources(t *testing.T) {
	service := NewMovieDetailAllService(&fakeMovieDetailStore{}, nil, nil)

	if service.providerTimeout < 20*time.Second {
		t.Fatalf("provider timeout = %s, want enough headroom for proxy-backed sources", service.providerTimeout)
	}
}

func TestMovieDetailAllServiceSucceedsWhenAnotherProviderCoolingDown(t *testing.T) {
	previous := supplementSourceHealth
	manager := NewSourceHealthManager()
	supplementSourceHealth = manager
	t.Cleanup(func() {
		supplementSourceHealth = previous
	})
	now := time.Date(2026, 5, 17, 8, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }
	for i := 0; i < sourceHealthCooldownFailures; i++ {
		manager.RecordFailure(fanzaSourceName, errors.New("context deadline exceeded"))
	}

	jav321Provider := &fakeDetailProvider{
		source: jav321SourceName,
		detail: MovieDetail{
			SourceMovieID:    "miaa00935",
			RawNumber:        "MIAA-935",
			NormalizedNumber: "MIAA935",
			DisplayNumber:    "MIAA-935",
			Title:            "jav321 detail",
			CoverURL:         "https://example.test/jav321.jpg",
			FetchedAt:        time.Now().UTC(),
		},
	}
	fanzaProvider := &fakeDetailProvider{source: fanzaSourceName}
	service := NewMovieDetailAllService(
		&fakeMovieDetailStore{},
		[]DetailProvider{fanzaProvider, jav321Provider},
		nil,
	)

	result, err := service.EnrichMovie(context.Background(), "MIAA-935")
	// jav321 enriched the movie, so the job succeeds even though fanza is cooling
	// down; the cooling-down source is reported as a partial-failure warning.
	if err != nil {
		t.Fatalf("EnrichMovie error = %v, want success when jav321 enriched", err)
	}
	if result.TotalFound != 1 || result.ProviderStatus[jav321SourceName] != "succeeded" {
		t.Fatalf("result = %+v, want jav321 success", result)
	}
	if result.ProviderStatus[fanzaSourceName] != "cooling_down" {
		t.Fatalf("provider status = %+v, want fanza cooling_down", result.ProviderStatus)
	}
	if fanzaProvider.sourceMovieID != "" {
		t.Fatalf("fanza detail should not run while cooling down, got %q", fanzaProvider.sourceMovieID)
	}
}

func TestMovieDetailAllServiceSkipsLowConfidenceSearchCandidate(t *testing.T) {
	fanzaProvider := &fakeDetailProvider{source: fanzaSourceName}
	searchProvider := &fakeSearchProvider{
		source: fanzaSourceName,
		results: []MovieSearchCandidate{
			{
				Source:           fanzaSourceName,
				SourceMovieID:    "125umd1010",
				RawNumber:        "UMD-1010",
				NormalizedNumber: "UMD1010",
				Confidence:       0.70,
			},
		},
	}
	service := NewMovieDetailAllService(
		&fakeMovieDetailStore{},
		[]DetailProvider{fanzaProvider},
		[]SearchProvider{searchProvider},
	)

	result, err := service.EnrichMovie(context.Background(), "UMD-1010")
	if err == nil {
		t.Fatal("expected low-confidence candidate to fail source=all")
	}
	if fanzaProvider.sourceMovieID != "" {
		t.Fatalf("fanza detail should not run, got sourceMovieID %q", fanzaProvider.sourceMovieID)
	}
	if result == nil || result.TotalFound != 0 || len(result.Errors) != 1 {
		t.Fatalf("result = %+v, want one source error and no details", result)
	}
}

func TestMovieDetailAllServiceReturnsCanceledWhenParentContextCancelsAllProviders(t *testing.T) {
	slowProvider := &blockingDetailProvider{source: javlibrarySourceName}
	service := NewMovieDetailAllService(
		&fakeMovieDetailStore{},
		[]DetailProvider{slowProvider},
		nil,
	)
	service.providerTimeout = 0

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := service.EnrichMovie(ctx, "UMD-1010")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("EnrichMovie error = %v, want context.Canceled", err)
	}
	if result == nil || result.ProviderStatus[javlibrarySourceName] != "canceled" {
		t.Fatalf("result = %+v, want canceled provider status", result)
	}
}

func TestMovieDetailSearchKeywordMapsFANZACIDToDisplayNumber(t *testing.T) {
	if got := movieDetailSearchKeyword("125umd1010"); got != "UMD-1010" {
		t.Fatalf("movieDetailSearchKeyword = %q, want UMD-1010", got)
	}
	if got := movieDetailSearchKeyword("prestige:SIVR-438"); got != "SIVR-438" {
		t.Fatalf("movieDetailSearchKeyword with avbase id = %q, want SIVR-438", got)
	}
}

func TestMovieDetailResultWarningSummarizesPartialFailures(t *testing.T) {
	result := &MovieDetailResult{
		Source: allSourceName,
		Details: []MovieDetailProviderResult{
			{Source: avbaseSourceName},
		},
		ProviderStatus: map[string]string{
			avbaseSourceName:     "succeeded",
			javlibrarySourceName: "failed",
			javbusSourceName:     "failed",
		},
		Errors: map[string]string{
			javlibrarySourceName: "cloudflare challenge returned",
			javbusSourceName:     "no high-confidence javbus candidate for SIVR-397",
		},
	}

	got := movieDetailResultWarning(result)
	if got == nil {
		t.Fatal("movieDetailResultWarning returned nil")
	}
	if !strings.Contains(*got, "partial failures") ||
		!strings.Contains(*got, "javbus=no high-confidence javbus candidate for SIVR-397") ||
		!strings.Contains(*got, "javlibrary=cloudflare challenge returned") {
		t.Fatalf("warning = %q", *got)
	}
}
