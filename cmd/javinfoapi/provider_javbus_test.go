package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestJavBusFetchMovieDetailFromHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ja/UMD-1010" {
			http.NotFound(w, r)
			return
		}
		if _, err := r.Cookie("existmag"); err != nil {
			t.Fatalf("existmag cookie is required")
		}
		_, _ = w.Write([]byte(`<html><body>
			<a class="bigImage" href="/cover/umd1010_b.jpg"><img src="/cover/umd1010_b.jpg" title="妹が会社のイベントで同僚と上京してきた"></a>
			<div class="col-md-3 info">
				<p><span>品番:</span> <span>UMD-1010</span></p>
				<p><span>発売日:</span> 2026-07-08</p>
				<p><span>収録時間:</span> 120分</p>
				<p><span>メーカー:</span> <a>LEO</a></p>
				<p><span>レーベル:</span> <a>LEO</a></p>
				<p><span>シリーズ:</span> <a>妹シリーズ</a></p>
			</div>
			<span class="genre"><label><a>姉・妹</a></label></span>
			<span class="genre"><label><a>巨乳</a></label></span>
			<div id="sample-waterfall"><a href="/sample/umd1010-1.jpg">sample</a></div>
			<div class="star-name"><a title="糸井瑠花">糸井瑠花</a></div>
		</body></html>`))
	}))
	defer server.Close()

	client := NewJavBusClientWithBaseURL(server.URL + "/")
	detail, err := client.FetchMovieDetail(context.Background(), "UMD-1010")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}
	if detail.Source != javbusSourceName || detail.SourceMovieID != "UMD-1010" {
		t.Fatalf("identity = %+v", detail)
	}
	if detail.DisplayNumber != "UMD-1010" || detail.NormalizedNumber != "UMD1010" {
		t.Fatalf("number fields = %+v", detail)
	}
	if detail.ReleaseDate == nil || detail.ReleaseDate.Format("2006-01-02") != "2026-07-08" {
		t.Fatalf("release date = %+v", detail.ReleaseDate)
	}
	if detail.RuntimeMins == nil || *detail.RuntimeMins != 120 {
		t.Fatalf("runtime = %+v", detail.RuntimeMins)
	}
	if detail.MakerName != "LEO" || detail.LabelName != "LEO" || detail.SeriesName != "妹シリーズ" {
		t.Fatalf("maker/label/series = %+v", detail)
	}
	if len(detail.CategoryNames) != 2 || detail.CategoryNames[1] != "巨乳" {
		t.Fatalf("categories = %+v", detail.CategoryNames)
	}
	if len(detail.ActorNames) != 1 || detail.ActorNames[0] != "糸井瑠花" {
		t.Fatalf("actors = %+v", detail.ActorNames)
	}
	if detail.CoverURL != server.URL+"/cover/umd1010_b.jpg" {
		t.Fatalf("cover = %q", detail.CoverURL)
	}
	if len(detail.SampleImageURLs) != 1 || detail.SampleImageURLs[0] != server.URL+"/sample/umd1010-1.jpg" {
		t.Fatalf("sample images = %+v", detail.SampleImageURLs)
	}
}

func TestJavBusSearchMovieFromHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ja/search/UMD-1010" && r.URL.Path != "/ja/uncensored/search/UMD-1010" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><body>
			<a class="movie-box" href="/ja/UMD-1010">
				<div><img src="/thumbs/umd1010.jpg"></div>
				<div><span>妹が会社のイベントで同僚と上京してきた<br><date>UMD-1010</date><date>2026-07-08</date></span></div>
			</a>
		</body></html>`))
	}))
	defer server.Close()

	client := NewJavBusClientWithBaseURL(server.URL + "/")
	candidates, err := client.SearchMovie(context.Background(), "UMD-1010")
	if err != nil {
		t.Fatalf("SearchMovie returned error: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("len(candidates) = %d, want 1: %+v", len(candidates), candidates)
	}
	got := candidates[0]
	if got.SourceMovieID != "UMD-1010" || got.DisplayNumber != "UMD-1010" || got.NormalizedNumber != "UMD1010" {
		t.Fatalf("candidate identity = %+v", got)
	}
	if got.CoverURL != server.URL+"/cover/umd1010_b.jpg" {
		t.Fatalf("candidate cover = %q", got.CoverURL)
	}
	if got.Confidence < 0.7 {
		t.Fatalf("candidate confidence = %.2f, want usable fallback", got.Confidence)
	}
}

func TestJavBusFetchMovieDetailRejectsAgeVerificationPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><head><title>Age Verification JavBus - JavBus</title></head><body>
			<h4 class="modal-title">你是否已經成年?</h4>
			<input id="verifycode" name="verifycode">
		</body></html>`))
	}))
	defer server.Close()

	client := NewJavBusClientWithBaseURL(server.URL + "/")
	if _, err := client.FetchMovieDetail(context.Background(), "UMD-1010"); err == nil {
		t.Fatal("FetchMovieDetail returned nil error for age verification page")
	}
}
