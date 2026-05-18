package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestMovieDetailFieldValues(t *testing.T) {
	releaseDate := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	detail := MovieDetail{
		RawNumber:        "SIVR-438",
		NormalizedNumber: "SIVR438",
		DisplayNumber:    "SIVR-438",
		Title:            "detail title",
		ReleaseDate:      &releaseDate,
		RuntimeMins:      intPtr(120),
		MakerName:        "Maker",
		LabelName:        "Label",
		SeriesName:       "Series",
		CategoryNames:    []string{"Drama", "Featured"},
		ActorNames:       []string{"Actor A"},
		Summary:          "detail summary",
		Score:            floatPtr(4.5),
		CoverURL:         "https://example.test/full.jpg",
		CoverThumbURL:    "https://example.test/thumb.jpg",
		SampleImageURLs:  []string{"https://example.test/1.jpg", "https://example.test/2.jpg"},
		SampleMovieURL:   "https://example.test/sample.mp4",
	}

	fields, err := movieDetailFieldValues(detail)
	if err != nil {
		t.Fatalf("movieDetailFieldValues returned error: %v", err)
	}

	assertField := func(name, want string) {
		t.Helper()
		if fields[name] != want {
			t.Fatalf("fields[%s] = %q, want %q", name, fields[name], want)
		}
	}
	assertField("title", "detail title")
	assertField("release_date", "2024-01-02")
	assertField("runtime_mins", "120")
	assertField("maker_name", "Maker")
	assertField("label_name", "Label")
	assertField("series_name", "Series")
	assertField("summary", "detail summary")
	assertField("score", "4.5")
	assertField("cover_url", "https://example.test/full.jpg")
	assertField("cover_thumb_url", "https://example.test/thumb.jpg")
	assertField("sample_movie_url", "https://example.test/sample.mp4")
	assertField("display_number", "SIVR-438")

	var categories []string
	if err := json.Unmarshal([]byte(fields["category_names"]), &categories); err != nil {
		t.Fatalf("category_names is not JSON: %v", err)
	}
	if len(categories) != 2 || categories[0] != "Drama" || categories[1] != "Featured" {
		t.Fatalf("categories = %+v", categories)
	}

	if _, ok := fields["empty"]; ok {
		t.Fatal("unexpected empty field")
	}
}

func TestMovieDetailFieldValuesCleansSummaryHTML(t *testing.T) {
	detail := MovieDetail{
		RawNumber:        "SIVR-438",
		NormalizedNumber: "SIVR438",
		DisplayNumber:    "SIVR-438",
		Title:            "detail title",
		CoverURL:         "https://example.test/full.jpg",
		Summary:          "<p>Line one<br>Line&nbsp;<b>two</b></p><script>alert(1)</script>",
	}

	fields, err := movieDetailFieldValues(detail)
	if err != nil {
		t.Fatalf("movieDetailFieldValues returned error: %v", err)
	}

	if got, want := fields["summary"], "Line one\nLine two"; got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}

func floatPtr(v float64) *float64 {
	return &v
}
