package main

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func intPtr(v int) *int {
	return &v
}

type fakeDetailProvider struct {
	source        string
	sourceMovieID string
	detail        MovieDetail
}

func (p *fakeDetailProvider) Source() string { return p.source }

func (p *fakeDetailProvider) FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error) {
	p.sourceMovieID = sourceMovieID
	return p.detail, nil
}

type fakeMovieDetailStore struct {
	mu           sync.Mutex
	detail       MovieDetail
	supplementID int64
	fieldID      int64
	refreshedID  int64
}

func (s *fakeMovieDetailStore) UpsertSourceMovieDetail(ctx context.Context, detail MovieDetail) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.detail = detail
	return nil
}

func (s *fakeMovieDetailStore) FindSupplementMovieForDetail(ctx context.Context, detail MovieDetail) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.supplementID = 42
	return s.supplementID, nil
}

func (s *fakeMovieDetailStore) UpsertSupplementMovieFieldValues(ctx context.Context, supplementMovieID int64, detail MovieDetail) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fieldID = supplementMovieID
	return nil
}

func (s *fakeMovieDetailStore) RefreshResolvedMovie(ctx context.Context, supplementMovieID int64) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshedID = supplementMovieID
	return 1, nil
}

func TestMovieDetailServiceEnrichMovie(t *testing.T) {
	fetchedAt := time.Date(2026, 5, 9, 12, 0, 0, 0, time.UTC)
	provider := &fakeDetailProvider{
		source: "avbase",
		detail: MovieDetail{
			SourceMovieID:    "prestige:SIVR-438",
			RawNumber:        "SIVR-438",
			NormalizedNumber: "SIVR438",
			DisplayNumber:    "SIVR-438",
			Title:            "detail title",
			RuntimeMins:      intPtr(120),
			CategoryNames:    []string{"Drama"},
			RawData:          json.RawMessage(`{"ok":true}`),
			FetchedAt:        fetchedAt,
		},
	}
	store := &fakeMovieDetailStore{}
	service := NewMovieDetailService(provider, store)

	result, err := service.EnrichMovie(context.Background(), "prestige:SIVR-438")
	if err != nil {
		t.Fatalf("EnrichMovie returned error: %v", err)
	}

	if provider.sourceMovieID != "prestige:SIVR-438" {
		t.Fatalf("provider sourceMovieID = %q", provider.sourceMovieID)
	}
	if store.detail.Source != "avbase" {
		t.Fatalf("stored detail source = %q, want avbase", store.detail.Source)
	}
	if store.detail.SourceMovieID != "prestige:SIVR-438" {
		t.Fatalf("stored source movie id = %q", store.detail.SourceMovieID)
	}
	if store.detail.DisplayNumber != "SIVR-438" {
		t.Fatalf("display number = %q", store.detail.DisplayNumber)
	}
	if store.fieldID != 42 || store.refreshedID != 42 {
		t.Fatalf("fieldID/refreshedID = %d/%d, want 42/42", store.fieldID, store.refreshedID)
	}
	if result.SupplementMovieID != 42 || result.ResolvedRefreshed != 1 {
		t.Fatalf("result = %+v, want supplement 42 and one refresh", result)
	}
}

func TestMovieDetailServiceRejectsLowQualityDefaultPage(t *testing.T) {
	provider := &fakeDetailProvider{
		source: fc2SourceName,
		detail: MovieDetail{
			Title:       "コンテンツマーケット",
			CoverURL:    "https://adult.contents.fc2.com/assets/main_logo.png",
			RuntimeMins: intPtr(62),
		},
	}
	store := &fakeMovieDetailStore{}
	service := NewMovieDetailService(provider, store)

	_, err := service.EnrichMovie(context.Background(), "FC2-PPV-1234567")
	if err == nil {
		t.Fatal("EnrichMovie returned nil error for default page detail")
	}
	if store.detail.Source != "" {
		t.Fatalf("low quality detail was written: %+v", store.detail)
	}
}
