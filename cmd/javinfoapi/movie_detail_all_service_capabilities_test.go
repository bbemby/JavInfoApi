package main

import (
	"context"
	"testing"
	"time"
)

func TestMovieDetailAllServiceReportsProviderStatus(t *testing.T) {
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
	service := NewMovieDetailAllService(
		&fakeMovieDetailStore{},
		[]DetailProvider{fanzaProvider},
		nil,
	)

	result, err := service.EnrichMovie(context.Background(), "UMD-1010")
	if err != nil {
		t.Fatalf("EnrichMovie returned error: %v", err)
	}
	if result.ProviderStatus[fanzaSourceName] != "succeeded" {
		t.Fatalf("provider status = %+v, want fanza succeeded", result.ProviderStatus)
	}
	if result.ProviderStatus[avbaseSourceName] != "unavailable" {
		t.Fatalf("provider status = %+v, want avbase unavailable", result.ProviderStatus)
	}
}
