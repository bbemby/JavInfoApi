package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAVBaseGetAllTalentFilmography(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><body><script id="__NEXT_DATA__" type="application/json">{"buildId":"build123"}</script></body></html>`))
		case strings.HasPrefix(r.URL.Path, "/_next/data/build123/talents/") && r.URL.Query().Get("page") == "2":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"pageProps":{"talent":{"id":67596,"name":"糸井瑠花"},"works":[{"id":2,"prefix":"s1","work_id":"SSIS-123","title":"second","min_date":"2024-02-03","actors":[{"name":"糸井瑠花"}]}],"total":31,"page":2}}`))
		case strings.HasPrefix(r.URL.Path, "/_next/data/build123/talents/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"pageProps":{"talent":{"id":67596,"name":"糸井瑠花"},"works":[{"id":1,"prefix":"prestige","work_id":"ABP-588","title":"first","min_date":"2024-01-02","actors":[{"name":"糸井瑠花"},{"name":"共演者"}]}],"total":31,"page":1}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewAVBaseClientWithBaseURL(server.URL + "/")
	items, err := client.GetAllTalentFilmography(context.Background(), "糸井瑠花")
	if err != nil {
		t.Fatalf("GetAllTalentFilmography returned error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if items[0].Source != "avbase" || items[0].SourceActorID != "67596" || items[0].SourceActorName != "糸井瑠花" {
		t.Fatalf("unexpected actor/source fields: %+v", items[0])
	}
	if items[0].SourceMovieID != "prestige:ABP-588" || items[0].RawNumber != "ABP-588" || items[0].NormalizedNumber != "ABP588" {
		t.Fatalf("unexpected identity fields: %+v", items[0])
	}
	if items[0].Title != "first" || items[0].ReleaseDate == nil || items[0].ReleaseDate.Format("2006-01-02") != "2024-01-02" {
		t.Fatalf("unexpected metadata fields: %+v", items[0])
	}
	if len(items[0].ActorNames) != 2 || items[0].ActorNames[1] != "共演者" {
		t.Fatalf("unexpected actors: %+v", items[0].ActorNames)
	}
	if items[1].SourceMovieID != "s1:SSIS-123" || items[1].NormalizedNumber != "SSIS123" {
		t.Fatalf("unexpected second item: %+v", items[1])
	}
}
