package main

import (
	"testing"
	"time"
)

func TestApplySupplementFieldsPreservesR18BaseAndFillsMissingEnhancements(t *testing.T) {
	releaseDate := "2023-03-07"
	runtime := 120
	jacket := "https://r18.example/miaa777pl.jpg"
	comment := "r18 comment"
	video := Video{
		ContentID:     "miaa777",
		RuntimeMins:   &runtime,
		ReleaseDate:   &releaseDate,
		JacketFullURL: &jacket,
		CommentJa:     &comment,
	}

	applySupplementResolvedFields(&video, map[string][]FieldCandidate{
		"runtime_mins":     {{Value: "115", Source: jav321SourceName, Confidence: 0.85}},
		"release_date":     {{Value: "2023-03-03", Source: jav321SourceName, Confidence: 0.85}},
		"cover_url":        {{Value: "https://supp.example/miaa777pl.jpg", Source: fanzaSourceName, Confidence: 0.85}},
		"sample_movie_url": {{Value: "https://supp.example/sample.mp4", Source: fanzaSourceName, Confidence: 0.85}},
		"summary":          {{Value: "supplement summary", Source: fanzaSourceName, Confidence: 0.85}},
		"score":            {{Value: "4.2", Source: javlibrarySourceName, Confidence: 0.85}},
	})

	if video.RuntimeMins == nil || *video.RuntimeMins != 120 {
		t.Fatalf("runtime = %+v, want existing r18 runtime", video.RuntimeMins)
	}
	if video.ReleaseDate == nil || *video.ReleaseDate != "2023-03-07" {
		t.Fatalf("release_date = %+v, want existing r18 release date", video.ReleaseDate)
	}
	if video.JacketFullURL == nil || *video.JacketFullURL != jacket {
		t.Fatalf("jacket_full_url = %+v, want existing r18 cover", video.JacketFullURL)
	}
	if video.SampleURL == nil || *video.SampleURL != "https://supp.example/sample.mp4" {
		t.Fatalf("sample_url = %+v, want supplement sample movie", video.SampleURL)
	}
	if video.Summary == nil || *video.Summary != comment {
		t.Fatalf("summary = %+v, want r18 comment before supplement summary", video.Summary)
	}
	if video.Score == nil || *video.Score != 4.2 {
		t.Fatalf("score = %+v, want supplement score", video.Score)
	}
	if video.MetaProvider == nil || *video.MetaProvider != javlibrarySourceName {
		t.Fatalf("meta_provider = %+v, want score source when summary uses r18 comment", video.MetaProvider)
	}
}

func TestApplySupplementFieldsCleansBaseSummaryHTML(t *testing.T) {
	comment := "<p>Base&nbsp;line<br><b>second</b></p>"
	video := Video{
		ContentID: "miaa777",
		CommentJa: &comment,
	}

	applySupplementResolvedFields(&video, map[string][]FieldCandidate{
		"summary": {{Value: "<p>supplement summary</p>", Source: fanzaSourceName, Confidence: 0.85}},
	})

	if video.Summary == nil || *video.Summary != "Base line\nsecond" {
		t.Fatalf("summary = %+v, want cleaned r18 comment", video.Summary)
	}
}

func TestApplySupplementFieldsFillsMissingValuesFieldByField(t *testing.T) {
	oldFetchedAt := time.Date(2026, 5, 17, 10, 0, 0, 0, time.UTC)
	newFetchedAt := oldFetchedAt.Add(time.Hour)
	video := Video{ContentID: "miaa777"}

	applySupplementResolvedFields(&video, map[string][]FieldCandidate{
		"runtime_mins": {
			{Value: "115", Source: jav321SourceName, Confidence: 0.85, FetchedAt: newFetchedAt},
			{Value: "120", Source: fanzaSourceName, Confidence: 0.85, FetchedAt: oldFetchedAt},
		},
		"cover_url": {
			{Value: "https://jav321.example/cover.jpg", Source: jav321SourceName, Confidence: 0.85, FetchedAt: newFetchedAt},
			{Value: "https://fanza.example/cover.jpg", Source: fanzaSourceName, Confidence: 0.85, FetchedAt: oldFetchedAt},
		},
		"sample_image_urls": {
			{Value: `["https://jav321.example/1.jpg","https://jav321.example/2.jpg"]`, Source: jav321SourceName, Confidence: 0.85, FetchedAt: newFetchedAt},
		},
		"summary": {
			{Value: "fanza summary", Source: fanzaSourceName, Confidence: 0.85, FetchedAt: oldFetchedAt},
		},
		"score": {
			{Value: "4.8", Source: javlibrarySourceName, Confidence: 0.85, FetchedAt: oldFetchedAt},
		},
	})

	if video.RuntimeMins == nil || *video.RuntimeMins != 120 {
		t.Fatalf("runtime = %+v, want fanza value by runtime priority", video.RuntimeMins)
	}
	if video.JacketFullURL == nil || *video.JacketFullURL != "https://fanza.example/cover.jpg" {
		t.Fatalf("jacket_full_url = %+v, want fanza cover by cover priority", video.JacketFullURL)
	}
	if len(video.SampleImageURLs) != 2 || video.SampleImageURLs[0] != "https://jav321.example/1.jpg" {
		t.Fatalf("sample_image_urls = %+v, want jav321 sample images", video.SampleImageURLs)
	}
	if video.Summary == nil || *video.Summary != "fanza summary" {
		t.Fatalf("summary = %+v, want fanza summary", video.Summary)
	}
	if video.Score == nil || *video.Score != 4.8 {
		t.Fatalf("score = %+v, want javlibrary score", video.Score)
	}
	if video.MetaProvider == nil || *video.MetaProvider != javlibrarySourceName {
		t.Fatalf("meta_provider = %+v, want score source when score is displayed", video.MetaProvider)
	}
}

func TestApplySupplementFieldsCleansSupplementSummaryHTML(t *testing.T) {
	video := Video{ContentID: "miaa777"}

	applySupplementResolvedFields(&video, map[string][]FieldCandidate{
		"summary": {
			{
				Value:      "<p>Line one<br>Line&nbsp;<b>two</b></p><script>alert(1)</script>",
				Source:     fanzaSourceName,
				Confidence: 0.85,
			},
		},
	})

	if video.Summary == nil || *video.Summary != "Line one\nLine two" {
		t.Fatalf("summary = %+v, want cleaned supplement summary", video.Summary)
	}
	if video.MetaProvider == nil || *video.MetaProvider != fanzaSourceName {
		t.Fatalf("meta_provider = %+v, want summary source", video.MetaProvider)
	}
}

func TestSelectSupplementMovieCandidateForVideoUsesTopCurrentCandidate(t *testing.T) {
	got, ok := selectSupplementMovieCandidateForVideo([]supplementMovieVideoCandidate{
		{SupplementMovieID: 481, CandidateContentID: "miaa777", Score: 105, Status: MovieMatchCandidateStatusCandidate},
		{SupplementMovieID: 481, CandidateContentID: "miaa00777", Score: 98, Status: MovieMatchCandidateStatusCandidate},
	}, "miaa777")

	if !ok || got != 481 {
		t.Fatalf("candidate = %d ok=%v, want supplement 481 for top current candidate", got, ok)
	}
}

func TestSelectSupplementMovieCandidateForVideoRejectsNonTopCurrentCandidate(t *testing.T) {
	got, ok := selectSupplementMovieCandidateForVideo([]supplementMovieVideoCandidate{
		{SupplementMovieID: 481, CandidateContentID: "miaa777", Score: 98, Status: MovieMatchCandidateStatusCandidate},
		{SupplementMovieID: 481, CandidateContentID: "miaa00777", Score: 105, Status: MovieMatchCandidateStatusCandidate},
	}, "miaa777")

	if ok || got != 0 {
		t.Fatalf("candidate = %d ok=%v, want no supplement when current video is not top candidate", got, ok)
	}
}
