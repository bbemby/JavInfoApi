package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFANZAFetchMovieDetailFromMonoHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mono/dvd/-/detail/=/cid=125umd1010/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><body>
            <h1 id="title">妹が会社のイベントで同僚と上京してきた UMD-1010</h1>
            <meta property="og:image" content="https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010pl.jpg">
            <input type="hidden" name="ga4SendProduct" value="{&quot;review_star_avg&quot;:4.71}">
            <div id="sample-image-block">
              <a href="https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010jp-1.jpg"><img src="https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010js-1.jpg"></a>
              <a href="//pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010jp-2.jpg"><img src="//pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010js-2.jpg"></a>
            </div>
            <script>
              var sampleMovieURL = "https://cc3001.dmm.co.jp/litevideo/freepv/1/125/125umd1010/125umd1010mhb.mp4";
            </script>
            <table>
              <tr><td>品番：</td><td>UMD-1010</td></tr>
              <tr><td>発売日：</td><td>2026/07/08</td></tr>
              <tr><td>収録時間：</td><td>120分</td></tr>
              <tr><td>メーカー：</td><td>LEO</td></tr>
              <tr><td>レーベル：</td><td>LEO</td></tr>
              <tr><td>ジャンル：</td><td>姉・妹  巨乳</td></tr>
              <tr><td>出演者：</td><td>凰華りん 糸井瑠花</td></tr>
            </table>
        </body></html>`))
	}))
	defer server.Close()

	client := NewFANZAClientWithBaseURL(server.URL + "/")
	detail, err := client.FetchMovieDetail(context.Background(), "125umd1010")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}
	if detail.Source != fanzaSourceName || detail.SourceMovieID != "125umd1010" {
		t.Fatalf("identity = %+v", detail)
	}
	if detail.RawNumber != "UMD-1010" || detail.NormalizedNumber != "UMD1010" || detail.DisplayNumber != "UMD-1010" {
		t.Fatalf("number fields = %+v", detail)
	}
	if detail.ReleaseDate == nil || detail.ReleaseDate.Format("2006-01-02") != "2026-07-08" {
		t.Fatalf("release date = %+v", detail.ReleaseDate)
	}
	if detail.RuntimeMins == nil || *detail.RuntimeMins != 120 {
		t.Fatalf("runtime = %+v", detail.RuntimeMins)
	}
	if detail.MakerName != "LEO" || detail.LabelName != "LEO" {
		t.Fatalf("maker/label = %+v", detail)
	}
	if len(detail.CategoryNames) != 2 || detail.CategoryNames[1] != "巨乳" {
		t.Fatalf("categories = %+v", detail.CategoryNames)
	}
	if len(detail.ActorNames) != 2 || detail.ActorNames[1] != "糸井瑠花" {
		t.Fatalf("actors = %+v", detail.ActorNames)
	}
	if detail.CoverURL != "https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010pl.jpg" {
		t.Fatalf("cover = %q", detail.CoverURL)
	}
	if detail.CoverThumbURL != "https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010ps.jpg" {
		t.Fatalf("thumb cover = %q", detail.CoverThumbURL)
	}
	if detail.SampleImageURLs == nil {
		t.Fatal("sample image urls should be an empty slice, not nil")
	}
	if len(detail.SampleImageURLs) != 2 || detail.SampleImageURLs[1] != "https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010jp-2.jpg" {
		t.Fatalf("sample image urls = %+v", detail.SampleImageURLs)
	}
	if detail.SampleMovieURL != "https://cc3001.dmm.co.jp/litevideo/freepv/1/125/125umd1010/125umd1010mhb.mp4" {
		t.Fatalf("sample movie url = %q", detail.SampleMovieURL)
	}
	if detail.Score == nil || *detail.Score != 4.71 {
		t.Fatalf("score = %+v, want 4.71", detail.Score)
	}
}

func TestFANZAFetchMovieDetailNormalizesDMMContentIDNumber(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mono/dvd/-/detail/=/cid=125umd1010/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><body>
            <h1 id="title">detail title</h1>
            <table><tr><td>品番：</td><td>125umd1010</td></tr></table>
        </body></html>`))
	}))
	defer server.Close()

	client := NewFANZAClientWithBaseURL(server.URL + "/")
	detail, err := client.FetchMovieDetail(context.Background(), "125umd1010")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}
	if detail.RawNumber != "UMD-1010" || detail.NormalizedNumber != "UMD1010" || detail.DisplayNumber != "UMD-1010" {
		t.Fatalf("number fields = %+v", detail)
	}
}

func TestFANZADetailFieldsCanonicalizesNoisyLabels(t *testing.T) {
	fields := fanzaDetailFields(`<table>
		<tr><td>中古品 その他説明 発売日：</td><td>2026/07/08</td></tr>
		<tr><td>商品情報 収録時間：</td><td>120分</td></tr>
	</table>`)
	if fields["発売日"] != "2026/07/08" {
		t.Fatalf("release field = %+v", fields)
	}
	if fields["収録時間"] != "120分" {
		t.Fatalf("runtime field = %+v", fields)
	}
}

func TestFANZAParseRuntimeHandlesClockText(t *testing.T) {
	got := fanzaParseRuntime("01:09:03")
	if got == nil || *got != 69 {
		t.Fatalf("01:09:03 runtime = %+v, want 69", got)
	}
	got = fanzaParseRuntime("38:33")
	if got == nil || *got != 38 {
		t.Fatalf("38:33 runtime = %+v, want 38", got)
	}
}

func TestFANZASearchMovieFromSimpleHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mono/dvd/-/search/=/searchstr=UMD001010/limit=120/sort=date/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><body>
          <a href="/mono/dvd/-/detail/=/cid=125umd1010/">
            <img alt="UMD-1010 妹が会社のイベント" src="https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010ps.jpg">
          </a>
          <p>発売日：2026/07/08</p>
        </body></html>`))
	}))
	defer server.Close()

	client := NewFANZAClientWithBaseURL(server.URL + "/")
	candidates, err := client.SearchMovie(context.Background(), "UMD-1010")
	if err != nil {
		t.Fatalf("SearchMovie returned error: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("len(candidates) = %d, want 1: %+v", len(candidates), candidates)
	}
	got := candidates[0]
	if got.SourceMovieID != "125umd1010" || got.DisplayNumber != "UMD-1010" || got.NormalizedNumber != "UMD1010" {
		t.Fatalf("candidate identity = %+v", got)
	}
	if got.ReleaseDate == nil || got.ReleaseDate.Format("2006-01-02") != "2026-07-08" {
		t.Fatalf("candidate date = %+v", got.ReleaseDate)
	}
	if got.Confidence < autoDetailCandidateConfidence {
		t.Fatalf("candidate confidence = %.2f, want auto-selectable", got.Confidence)
	}
}

func TestFANZASearchConfidenceTreatsDMMZeroPaddedKeywordAsSameNumber(t *testing.T) {
	if got := fanzaSearchConfidence("UMD001010", "UMD-1010"); got < autoDetailCandidateConfidence {
		t.Fatalf("fanzaSearchConfidence = %.2f, want auto-selectable", got)
	}
}

func TestFANZASearchMovieFallsBackToCIDWhenAltHasNoNumber(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mono/dvd/-/search/=/searchstr=UMD001010/limit=120/sort=date/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><body>
          <a href="https://www.dmm.co.jp/mono/dvd/-/detail/=/cid=125umd1010/" data-i3ref="?i3_ref=search">
            <span class="img"><img src="//pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010ps.jpg" alt="妹が会社のイベントで同僚と上京してきた"></span>
          </a>
        </body></html>`))
	}))
	defer server.Close()

	client := NewFANZAClientWithBaseURL(server.URL + "/")
	candidates, err := client.SearchMovie(context.Background(), "UMD-1010")
	if err != nil {
		t.Fatalf("SearchMovie returned error: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("len(candidates) = %d, want 1: %+v", len(candidates), candidates)
	}
	if got := candidates[0].DisplayNumber; got != "UMD-1010" {
		t.Fatalf("DisplayNumber = %q, want UMD-1010", got)
	}
}
