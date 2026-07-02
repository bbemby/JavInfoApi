package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

func TestAVBaseGetAllTalentFilmographyConcurrentPagesPreserveOrder(t *testing.T) {
	// total=150 over pageSize=30 => 5 pages. Page p returns one work CODE-00p so
	// the assembled order must be CODE-001..CODE-005 regardless of fetch timing.
	pageRE := regexp.MustCompile(`page=(\d+)`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<script id="__NEXT_DATA__" type="application/json">{"buildId":"build123"}</script>`))
		case strings.HasPrefix(r.URL.Path, "/_next/data/build123/talents/"):
			page := 1
			if m := pageRE.FindStringSubmatch(r.URL.RawQuery); m != nil {
				page, _ = strconv.Atoi(m[1])
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(fmt.Sprintf(`{"pageProps":{"talent":{"id":1,"name":"n"},"works":[{"id":%d,"prefix":"p","work_id":"CODE-00%d","title":"t%d","min_date":"2024-01-0%d","actors":[]}],"total":150,"page":%d}}`, page, page, page, page, page)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewAVBaseClientWithBaseURL(server.URL + "/")
	items, err := client.GetAllTalentFilmography(context.Background(), "n")
	if err != nil {
		t.Fatalf("GetAllTalentFilmography returned error: %v", err)
	}
	if len(items) != 5 {
		t.Fatalf("len(items) = %d, want 5", len(items))
	}
	for i, item := range items {
		want := fmt.Sprintf("CODE-00%d", i+1)
		if item.RawNumber != want {
			t.Fatalf("items[%d].RawNumber = %q, want %q (page order not preserved)", i, item.RawNumber, want)
		}
	}
}

func TestAVBaseGetAllTalentFilmographyRetriesTransientPageFailure(t *testing.T) {
	// total=60 => 2 pages. Page 2 fails once (500) then succeeds; the bounded
	// per-page retry must recover instead of failing the whole filmography.
	var page2Hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isPage2 := strings.Contains(r.URL.RawQuery, "page=2")
		switch {
		case r.URL.Path == "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<script id="__NEXT_DATA__" type="application/json">{"buildId":"build123"}</script>`))
		case strings.HasPrefix(r.URL.Path, "/_next/data/build123/talents/") && isPage2:
			if atomic.AddInt32(&page2Hits, 1) == 1 {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"pageProps":{"talent":{"id":1,"name":"n"},"works":[{"id":2,"prefix":"p","work_id":"CODE-002","title":"t2","min_date":"2024-02-02","actors":[]}],"total":60,"page":2}}`))
		case strings.HasPrefix(r.URL.Path, "/_next/data/build123/talents/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"pageProps":{"talent":{"id":1,"name":"n"},"works":[{"id":1,"prefix":"p","work_id":"CODE-001","title":"t1","min_date":"2024-01-01","actors":[]}],"total":60,"page":1}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewAVBaseClientWithBaseURL(server.URL + "/")
	items, err := client.GetAllTalentFilmography(context.Background(), "n")
	if err != nil {
		t.Fatalf("GetAllTalentFilmography returned error: %v", err)
	}
	if len(items) != 2 || items[1].RawNumber != "CODE-002" {
		t.Fatalf("expected page 2 to recover via retry, got %+v", items)
	}
	if got := atomic.LoadInt32(&page2Hits); got != 2 {
		t.Fatalf("page 2 hit %d times, want 2 (fail once + retry succeed)", got)
	}
}

func TestAVBaseGetAllTalentFilmographyRejectsExcessiveTotal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			_, _ = w.Write([]byte(`<script id="__NEXT_DATA__" type="application/json">{"buildId":"build123"}</script>`))
		case strings.HasPrefix(r.URL.Path, "/_next/data/build123/talents/"):
			_, _ = w.Write([]byte(fmt.Sprintf(`{"pageProps":{"talent":{"id":1,"name":"name"},"works":[],"total":%d,"page":1}}`, avbaseMaxFilmographyItems+1)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewAVBaseClientWithBaseURL(server.URL + "/")
	_, err := client.GetAllTalentFilmography(context.Background(), "name")
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("err = %v, want too large error", err)
	}
}

func TestAVBaseGetAllTalentFilmographyRefreshesStaleBuildID(t *testing.T) {
	buildID := "oldbuild"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			_, _ = w.Write([]byte(fmt.Sprintf(`<script id="__NEXT_DATA__" type="application/json">{"buildId":"%s"}</script>`, buildID)))
		case strings.HasPrefix(r.URL.Path, "/_next/data/oldbuild/talents/"):
			http.NotFound(w, r)
		case strings.HasPrefix(r.URL.Path, "/_next/data/newbuild/talents/"):
			_, _ = w.Write([]byte(`{"pageProps":{"talent":{"id":1,"name":"name"},"works":[{"id":1,"prefix":"abp","work_id":"001","title":"ok","min_date":"2024-01-02","actors":[]}],"total":1,"page":1}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewAVBaseClientWithBaseURL(server.URL + "/")
	client.cachedBuildID = "oldbuild"
	client.buildIDUntil = time.Now().Add(2 * time.Hour)
	buildID = "newbuild"

	items, err := client.GetAllTalentFilmography(context.Background(), "name")
	if err != nil {
		t.Fatalf("GetAllTalentFilmography returned error: %v", err)
	}
	if len(items) != 1 || items[0].Title != "ok" {
		t.Fatalf("items = %+v, want refreshed newbuild item", items)
	}
}

func TestAVBaseFetchMovieDetail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			_, _ = w.Write([]byte(`<script id="__NEXT_DATA__" type="application/json">{"buildId":"build123"}</script>`))
		case strings.HasPrefix(r.URL.Path, "/_next/data/build123/works/"):
			if r.URL.Query().Get("id") != "prestige:SIVR-438" {
				t.Fatalf("id query = %q", r.URL.Query().Get("id"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"pageProps": {
					"work": {
						"id": 99,
						"prefix": "prestige",
						"work_id": "SIVR-438",
						"title": "detail title",
						"min_date": "2024-01-02",
						"duration": 120,
						"maker": {"name": "Prestige"},
						"label": {"name": "SIVR"},
						"series": {"name": "Series Name"},
						"genres": [{"name": "Drama"}, {"name": "HD"}],
						"actors": [{"name": "糸井瑠花"}, {"name": "共演者"}],
						"image_url": "https://img.example/full.jpg",
						"thumbnail_url": "https://img.example/thumb.jpg",
						"sample_images": [{"url": "https://img.example/1.jpg"}, {"url": "https://img.example/2.jpg"}],
						"sample_movie_url": "https://movie.example/sample.mp4"
					}
				}
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewAVBaseClientWithBaseURL(server.URL + "/")
	detail, err := client.FetchMovieDetail(context.Background(), "prestige:SIVR-438")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}

	if detail.Source != avbaseSourceName || detail.SourceMovieID != "prestige:SIVR-438" {
		t.Fatalf("unexpected source identity: %+v", detail)
	}
	if detail.RawNumber != "SIVR-438" || detail.NormalizedNumber != "SIVR438" || detail.DisplayNumber != "SIVR-438" {
		t.Fatalf("unexpected number fields: %+v", detail)
	}
	if detail.Title != "detail title" || detail.ReleaseDate == nil || detail.ReleaseDate.Format("2006-01-02") != "2024-01-02" {
		t.Fatalf("unexpected title/date: %+v", detail)
	}
	if detail.RuntimeMins == nil || *detail.RuntimeMins != 120 {
		t.Fatalf("runtime = %+v, want 120", detail.RuntimeMins)
	}
	if detail.MakerName != "Prestige" || detail.LabelName != "SIVR" || detail.SeriesName != "Series Name" {
		t.Fatalf("unexpected maker fields: %+v", detail)
	}
	if len(detail.CategoryNames) != 2 || detail.CategoryNames[0] != "Drama" {
		t.Fatalf("categories = %+v", detail.CategoryNames)
	}
	if len(detail.ActorNames) != 2 || detail.ActorNames[1] != "共演者" {
		t.Fatalf("actors = %+v", detail.ActorNames)
	}
	if detail.CoverURL != "https://img.example/full.jpg" || detail.CoverThumbURL != "https://img.example/thumb.jpg" {
		t.Fatalf("unexpected covers: %+v", detail)
	}
	if len(detail.SampleImageURLs) != 2 || detail.SampleMovieURL != "https://movie.example/sample.mp4" {
		t.Fatalf("unexpected samples: %+v", detail)
	}
	if len(detail.RawData) == 0 {
		t.Fatal("expected raw data")
	}
}

func TestAVBaseFetchMovieDetailFallsBackToProductsAndCasts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			_, _ = w.Write([]byte(`<script id="__NEXT_DATA__" type="application/json">{"buildId":"build123"}</script>`))
		case strings.HasPrefix(r.URL.Path, "/_next/data/build123/works/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"pageProps": {
					"work": {
						"id": 925494,
						"prefix": "leo",
						"work_id": "UMD-1010",
						"title": "detail title",
						"min_date": "Wed Jul 08 2026 09:00:00 GMT+0900 (Japan Standard Time)",
						"genres": [{"name": "姉・妹"}],
						"casts": [
							{"actor": {"name": "凰華りん"}},
							{"actor": {"name": "糸井瑠花"}}
						],
						"products": [{
							"date": "Wed Jul 08 2026 09:00:00 GMT+0900 (Japan Standard Time)",
							"maker": {"name": "LEO"},
							"label": {"name": "LEO"},
							"series": {"name": "UMD Series"},
							"iteminfo": {"volume": "120"},
							"image_url": "https://img.example/full.jpg",
							"thumbnail_url": "https://img.example/thumb.jpg",
							"sample_image_urls": [
								{"url": "https://img.example/1.jpg"},
								{"image_url": "https://img.example/2.jpg"}
							]
						}]
					}
				}
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewAVBaseClientWithBaseURL(server.URL + "/")
	detail, err := client.FetchMovieDetail(context.Background(), "leo:UMD-1010")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}
	if detail.ReleaseDate == nil || detail.ReleaseDate.Format("2006-01-02") != "2026-07-08" {
		t.Fatalf("release date = %+v, want 2026-07-08", detail.ReleaseDate)
	}
	if detail.RuntimeMins == nil || *detail.RuntimeMins != 120 {
		t.Fatalf("runtime = %+v, want 120", detail.RuntimeMins)
	}
	if detail.MakerName != "LEO" || detail.LabelName != "LEO" || detail.SeriesName != "UMD Series" {
		t.Fatalf("unexpected product metadata: %+v", detail)
	}
	if detail.CoverURL != "https://img.example/full.jpg" || detail.CoverThumbURL != "https://img.example/thumb.jpg" {
		t.Fatalf("unexpected product covers: %+v", detail)
	}
	if len(detail.ActorNames) != 2 || detail.ActorNames[1] != "糸井瑠花" {
		t.Fatalf("actors = %+v", detail.ActorNames)
	}
	if len(detail.SampleImageURLs) != 2 || detail.SampleImageURLs[1] != "https://img.example/2.jpg" {
		t.Fatalf("sample images = %+v", detail.SampleImageURLs)
	}
}

func TestAVBaseGetRejectsOversizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", avbaseMaxResponseBytes+1)))
	}))
	defer server.Close()

	client := NewAVBaseClientWithBaseURL(server.URL + "/")
	_, err := client.get(context.Background(), server.URL+"/")
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("err = %v, want too large error", err)
	}
}
