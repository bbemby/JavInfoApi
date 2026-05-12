package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJavLibraryFetchMovieDetailFromHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ja/" || r.URL.Query().Get("v") != "javliabc123" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(javLibraryFixtureHTML()))
	}))
	defer server.Close()

	client := NewJavLibraryClientWithBaseURL(server.URL + "/ja/")
	detail, err := client.FetchMovieDetail(context.Background(), "javliabc123")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}
	if detail.Source != javlibrarySourceName || detail.SourceMovieID != "javliabc123" {
		t.Fatalf("identity = %+v", detail)
	}
	if detail.DisplayNumber != "SIVR-397" || detail.NormalizedNumber != "SIVR397" {
		t.Fatalf("number fields = %+v", detail)
	}
	if !strings.Contains(detail.Title, "糸井瑠花 解禁") {
		t.Fatalf("title = %q", detail.Title)
	}
	if detail.ReleaseDate == nil || detail.ReleaseDate.Format("2006-01-02") != "2025-02-26" {
		t.Fatalf("release date = %+v", detail.ReleaseDate)
	}
	if detail.RuntimeMins == nil || *detail.RuntimeMins != 120 {
		t.Fatalf("runtime = %+v", detail.RuntimeMins)
	}
	if detail.MakerName != "エスワン ナンバーワンスタイル" || detail.LabelName != "S1 NO.1 STYLE" || detail.SeriesName != "SIVR" {
		t.Fatalf("maker/label/series = %+v", detail)
	}
	if len(detail.CategoryNames) != 2 || detail.CategoryNames[1] != "美少女" {
		t.Fatalf("categories = %+v", detail.CategoryNames)
	}
	if len(detail.ActorNames) != 1 || detail.ActorNames[0] != "糸井瑠花" {
		t.Fatalf("actors = %+v", detail.ActorNames)
	}
	if detail.CoverURL != server.URL+"/img/sivr397.jpg" {
		t.Fatalf("cover = %q", detail.CoverURL)
	}
}

func TestJavLibrarySearchMovieFromHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ja/vl_searchbyid.php" && r.URL.Query().Get("keyword") == "SIVR-397":
			_, _ = w.Write([]byte(`<html><body>
				<div class="videos">
					<div class="video" id="vid_javliabc123">
						<a href="/ja/?v=javliabc123">
							<img src="/img/sivr397-thumb.jpg">
							<div class="id">SIVR-397</div>
							<div class="title">VR NO.1 STYLE 糸井瑠花 解禁</div>
						</a>
					</div>
				</div>
			</body></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewJavLibraryClientWithBaseURL(server.URL + "/ja/")
	candidates, err := client.SearchMovie(context.Background(), "SIVR-397")
	if err != nil {
		t.Fatalf("SearchMovie returned error: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("len(candidates) = %d, want 1: %+v", len(candidates), candidates)
	}
	got := candidates[0]
	if got.SourceMovieID != "javliabc123" || got.DisplayNumber != "SIVR-397" || got.NormalizedNumber != "SIVR397" {
		t.Fatalf("candidate identity = %+v", got)
	}
	if got.Confidence < autoDetailCandidateConfidence {
		t.Fatalf("candidate confidence = %.2f, want auto-selectable", got.Confidence)
	}
}

func TestJavLibraryRejectsCloudflarePage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<html><head><title>Just a moment...</title></head><body>Enable JavaScript and cookies to continue</body></html>`))
	}))
	defer server.Close()

	client := NewJavLibraryClientWithBaseURL(server.URL + "/ja/")
	if _, err := client.SearchMovie(context.Background(), "SIVR-397"); err == nil {
		t.Fatal("SearchMovie returned nil error for Cloudflare page")
	}
}

func javLibraryFixtureHTML() string {
	return `<html><body>
		<div id="video_title"><h3 class="post-title text"><a href="/ja/?v=javliabc123">SIVR-397 VR NO.1 STYLE 糸井瑠花 解禁</a></h3></div>
		<img id="video_jacket_img" src="/img/sivr397.jpg">
		<div id="video_id" class="item"><span class="header">品番:</span><span class="text">SIVR-397</span></div>
		<div id="video_date" class="item"><span class="header">発売日:</span><span class="text">2025-02-26</span></div>
		<div id="video_length" class="item"><span class="header">収録時間:</span><span><span class="text">120 分</span></span></div>
		<div id="video_maker" class="item"><span class="header">メーカー:</span><span class="text"><a>エスワン ナンバーワンスタイル</a></span></div>
		<div id="video_label" class="item"><span class="header">レーベル:</span><span class="text"><a>S1 NO.1 STYLE</a></span></div>
		<div id="video_series" class="item"><span class="header">シリーズ:</span><span class="text"><a>SIVR</a></span></div>
		<div id="video_genres" class="item"><span class="header">ジャンル:</span><span class="genre"><a>VR</a></span><span class="genre"><a>美少女</a></span></div>
		<div id="video_cast" class="item"><span class="header">出演者:</span><span class="star"><a>糸井瑠花</a></span></div>
	</body></html>`
}
