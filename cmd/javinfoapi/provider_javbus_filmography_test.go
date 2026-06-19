package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func readJavBusFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func TestParseJavBusStarID(t *testing.T) {
	body := readJavBusFixture(t, "javbus_star_search.html")
	if got := parseJavBusStarID(body, "三上悠亜"); got != "okq" {
		t.Fatalf("parseJavBusStarID(三上悠亜) = %q, want okq", got)
	}
	// A name that does not match any avatar title must not resolve a star.
	if got := parseJavBusStarID(body, "存在しない女優"); got != "" {
		t.Fatalf("parseJavBusStarID(non-existent) = %q, want empty", got)
	}
}

func TestParseStarFilmographyPage(t *testing.T) {
	body := readJavBusFixture(t, "javbus_star_page.html")
	c := NewJavBusClient()
	items := c.parseStarFilmographyPage("https://www.javbus.com/ja/star/okq", body)
	if len(items) < 20 {
		t.Fatalf("parsed %d items, want >= 20", len(items))
	}
	for _, it := range items {
		if it.Source != javbusSourceName {
			t.Fatalf("item source = %q, want javbus", it.Source)
		}
		if strings.TrimSpace(it.SourceMovieID) == "" || strings.TrimSpace(it.RawNumber) == "" {
			t.Fatalf("item missing id/number: %+v", it)
		}
		if strings.TrimSpace(it.NormalizedNumber) == "" {
			t.Fatalf("item missing normalized number: %+v", it)
		}
	}
}

func TestJavBusGetAllTalentFilmographyPaginates(t *testing.T) {
	search := readJavBusFixture(t, "javbus_star_search.html")
	page := readJavBusFixture(t, "javbus_star_page.html")
	var starHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/searchstar/"):
			w.Write(search)
		case strings.Contains(r.URL.Path, "/star/"):
			starHits++
			if starHits > 2 {
				// Third page onward: empty grid → loop must stop.
				w.Write([]byte("<html><body>no results</body></html>"))
				return
			}
			w.Write(page)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewJavBusClientWithBaseURL(srv.URL + "/")
	items, err := c.GetAllTalentFilmography(context.Background(), "三上悠亜")
	if err != nil {
		t.Fatalf("GetAllTalentFilmography error: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("expected filmography items")
	}
	// Both served pages are identical, so dedupe must collapse them to one page's worth.
	ids := map[string]struct{}{}
	for _, it := range items {
		ids[it.SourceMovieID] = struct{}{}
	}
	if len(ids) != len(items) {
		t.Fatalf("duplicate SourceMovieIDs leaked: %d items, %d unique", len(items), len(ids))
	}
}

func TestJavBusGetAllTalentFilmographyUnknownActressReturnsNil(t *testing.T) {
	search := readJavBusFixture(t, "javbus_star_search.html")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(search) // searchstar always returns the 三上悠亜 avatar
	}))
	defer srv.Close()
	c := NewJavBusClientWithBaseURL(srv.URL + "/")
	items, err := c.GetAllTalentFilmography(context.Background(), "別の女優")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if items != nil {
		t.Fatalf("want nil for name with no matching avatar, got %d items", len(items))
	}
}

func TestNewFilmographyProviderSupportsJavBus(t *testing.T) {
	provider, ok := newFilmographyProvider("javbus")
	if !ok || provider == nil {
		t.Fatal("javbus should be a filmography provider")
	}
	if provider.Source() != javbusSourceName {
		t.Fatalf("source = %q, want javbus", provider.Source())
	}
}
