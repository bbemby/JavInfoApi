package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJav321FetchMovieDetailFromHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/video/sivr00397" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(jav321FixtureHTML()))
	}))
	defer server.Close()

	client := NewJav321ClientWithBaseURL(server.URL + "/")
	detail, err := client.FetchMovieDetail(context.Background(), "sivr00397")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}
	if detail.Source != jav321SourceName || detail.SourceMovieID != "sivr00397" {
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
	if detail.MakerName != "エスワン ナンバーワンスタイル" {
		t.Fatalf("maker = %q", detail.MakerName)
	}
	if len(detail.ActorNames) != 1 || detail.ActorNames[0] != "糸井瑠花" {
		t.Fatalf("actors = %+v", detail.ActorNames)
	}
	if detail.CoverThumbURL != "http://pics.dmm.co.jp/digital/video/sivr00397/sivr00397ps.jpg" {
		t.Fatalf("thumb = %q", detail.CoverThumbURL)
	}
	if detail.CoverURL != "http://pics.dmm.co.jp//digital/video/sivr00397/sivr00397pl.jpg" {
		t.Fatalf("cover = %q", detail.CoverURL)
	}
	if len(detail.SampleImageURLs) != 1 || detail.SampleImageURLs[0] != "http://pics.dmm.co.jp/digital/video/sivr00397/sivr00397jp-1.jpg" {
		t.Fatalf("sample images = %+v", detail.SampleImageURLs)
	}
}

func TestJav321SearchMovieFollowsRedirectToDetail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			if err := r.ParseForm(); err != nil {
				t.Fatalf("ParseForm: %v", err)
			}
			if r.Form.Get("sn") != "SIVR-397" {
				t.Fatalf("sn = %q, want SIVR-397", r.Form.Get("sn"))
			}
			http.Redirect(w, r, "/video/sivr00397", http.StatusFound)
		case "/video/sivr00397":
			_, _ = w.Write([]byte(jav321FixtureHTML()))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewJav321ClientWithBaseURL(server.URL + "/")
	candidates, err := client.SearchMovie(context.Background(), "SIVR-397")
	if err != nil {
		t.Fatalf("SearchMovie returned error: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("len(candidates) = %d, want 1: %+v", len(candidates), candidates)
	}
	got := candidates[0]
	if got.SourceMovieID != "sivr00397" || got.DisplayNumber != "SIVR-397" || got.NormalizedNumber != "SIVR397" {
		t.Fatalf("candidate identity = %+v", got)
	}
	if got.Confidence < autoDetailCandidateConfidence {
		t.Fatalf("candidate confidence = %.2f, want auto-selectable", got.Confidence)
	}
}

func TestJav321FetchMovieDetailFallsBackToSearchForDisplayNumber(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/video/sivr397":
			http.NotFound(w, r)
		case "/search":
			http.Redirect(w, r, "/video/sivr00397", http.StatusFound)
		case "/video/sivr00397":
			_, _ = w.Write([]byte(jav321FixtureHTML()))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewJav321ClientWithBaseURL(server.URL + "/")
	detail, err := client.FetchMovieDetail(context.Background(), "SIVR-397")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}
	if detail.SourceMovieID != "sivr00397" || detail.DisplayNumber != "SIVR-397" {
		t.Fatalf("detail identity = %+v", detail)
	}
}

func jav321FixtureHTML() string {
	return `<html><body>
		<div class="panel-heading"><h3>【VR】VR NO.1 STYLE 糸井瑠花 解禁 <small>sivr-397 糸井瑠花</small></h3></div>
		<div class="panel-body"><div class="row">
			<div class="col-md-3"><img class="img-responsive" src="http://pics.dmm.co.jp/digital/video/sivr00397/sivr00397ps.jpg"></div>
			<div class="col-md-9">
				<b>出演者</b>: <a href="/star/1098399/1">糸井瑠花</a><br>
				<b>メーカー</b>: <a href="/company/s1/1">エスワン ナンバーワンスタイル</a><br>
				<b>シリーズ</b>: <a href="/series/sivr/1">SIVR</a><br>
				<b>ジャンル</b>: <a href="/genre/vr/1">VR</a> <a href="/genre/pretty/1">美少女</a><br>
				<b>品番</b>: sivr-397<br>
				<b>配信開始日</b>: 2025-02-26<br>
				<b>収録時間</b>: 120分<br>
			</div>
		</div></div>
		<div class="col-xs-12 col-md-12"><p><a href="/snapshot/sivr00397/1/0"><img class="img-responsive" src="http://pics.dmm.co.jp//digital/video/sivr00397/sivr00397pl.jpg"></a></p></div>
		<div class="col-xs-12 col-md-12"><p><a href="/snapshot/sivr00397/1/1"><img class="img-responsive" src="http://pics.dmm.co.jp/digital/video/sivr00397/sivr00397jp-1.jpg"></a></p></div>
	</body></html>`
}
