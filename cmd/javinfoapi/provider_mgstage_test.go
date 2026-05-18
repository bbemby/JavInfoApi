package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMGStageFetchMovieDetailFromHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/product/product_detail/UMD-1010/" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "curl/") {
			t.Fatalf("User-Agent = %q, want curl-style user agent", got)
		}
		_, _ = w.Write([]byte(`<html><head>
			<meta property="og:description" content="detail summary">
		</head><body>
			<div id="center_column"><div><h1>妹が会社のイベントで同僚と上京してきた</h1></div></div>
			<div class="detail_data">
				<div><h2><img src="/images/umd1010-thumb.jpg"></h2></div>
				<a id="EnlargeImage" href="/images/umd1010-cover.jpg">cover</a>
			</div>
			<div id="sample-photo"><dd><ul>
				<li><a href="/sample/umd1010-1.jpg">sample</a></li>
			</ul></dd></div>
			<table>
				<tr><th>品番：</th><td>UMD-1010</td></tr>
				<tr><th>商品発売日：</th><td>2026/07/08</td></tr>
				<tr><th>収録時間：</th><td>120min</td></tr>
				<tr><th>メーカー：</th><td>LEO</td></tr>
				<tr><th>レーベル：</th><td>LEO</td></tr>
				<tr><th>シリーズ：</th><td>妹シリーズ</td></tr>
				<tr><th>ジャンル：</th><td><a>姉・妹</a><a>巨乳</a></td></tr>
				<tr><th>出演：</th><td><a>糸井瑠花</a></td></tr>
			</table>
		</body></html>`))
	}))
	defer server.Close()

	client := NewMGStageClientWithBaseURL(server.URL + "/")
	detail, err := client.FetchMovieDetail(context.Background(), "UMD-1010")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}
	if detail.Source != mgstageSourceName || detail.SourceMovieID != "UMD-1010" {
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
	if detail.Summary != "detail summary" {
		t.Fatalf("summary = %q, want detail summary", detail.Summary)
	}
	if detail.CoverURL != server.URL+"/images/umd1010-cover.jpg" {
		t.Fatalf("cover = %q", detail.CoverURL)
	}
	if len(detail.SampleImageURLs) != 1 || detail.SampleImageURLs[0] != server.URL+"/sample/umd1010-1.jpg" {
		t.Fatalf("sample images = %+v", detail.SampleImageURLs)
	}
}

func TestMGStageSearchMovieFromHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/cSearch.php" || r.URL.Query().Get("search_word") != "UMD-1010" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><body>
			<div id="center_column"><ul class="product_list"><li>
				<h5><a href="/product/product_detail/UMD-1010/"><img src="/images/pf_o1_umd-1010.jpg" alt="妹が会社のイベント"></a></h5>
				<a class="title" href="/product/product_detail/UMD-1010/">妹が会社のイベント</a>
			</li></ul></div>
		</body></html>`))
	}))
	defer server.Close()

	client := NewMGStageClientWithBaseURL(server.URL + "/")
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
	if got.Confidence < autoDetailCandidateConfidence {
		t.Fatalf("candidate confidence = %.2f, want auto-selectable", got.Confidence)
	}
}

func TestMGStageSampleImagesSupportDLSamplePhotoContainer(t *testing.T) {
	raw := `<dl id="sample-photo">
		<dd><ul><li><a class="sample_image" href="https://image.mgstage.com/sample.jpg">sample</a></li></ul></dd>
	</dl>`

	got := mgstageSampleImages(raw)
	if len(got) != 1 || got[0] != "https://image.mgstage.com/sample.jpg" {
		t.Fatalf("sample images = %+v", got)
	}
}

func TestMGStageTitleSkipsEmptyNavigationHeading(t *testing.T) {
	raw := `<html><head>
		<meta property="og:title" content="OG title：MGS動画">
	</head><body>
		<h1><a href="/"></a></h1>
		<h1 class="tag">Real movie title</h1>
	</body></html>`

	if got := mgstageTitle(raw); got != "Real movie title" {
		t.Fatalf("mgstageTitle = %q, want real title", got)
	}
}
