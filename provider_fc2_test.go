package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFC2FetchMovieDetailFromHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/article/1234567/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><head>
			<meta property="og:title" content="個人撮影サンプル FC2-PPV-1234567">
			<meta property="og:image" content="https://adult.contents.fc2.com/article/1234567/main.jpg">
		</head><body>
			<h1>個人撮影サンプル</h1>
			<dl>
				<dt>販売日</dt><dd>2026/05/10</dd>
				<dt>収録時間</dt><dd>87分</dd>
				<dt>販売者</dt><dd>sample seller</dd>
				<dt>ジャンル</dt><dd>素人 個人撮影</dd>
				<dt>出演者</dt><dd>糸井瑠花</dd>
			</dl>
			<a class="sample" href="/article/1234567/sample-1.jpg"><img src="/article/1234567/thumb.jpg"></a>
			<script>var sample = "https://adult.contents.fc2.com/article/1234567/sample.mp4";</script>
		</body></html>`))
	}))
	defer server.Close()

	client := NewFC2ClientWithBaseURL(server.URL + "/")
	detail, err := client.FetchMovieDetail(context.Background(), "FC2-PPV-001234567")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}
	if detail.Source != fc2SourceName || detail.SourceMovieID != "1234567" {
		t.Fatalf("identity = %+v", detail)
	}
	if detail.RawNumber != "FC2-PPV-1234567" || detail.NormalizedNumber != "FC2PPV1234567" || detail.DisplayNumber != "FC2-PPV-1234567" {
		t.Fatalf("number fields = %+v", detail)
	}
	if detail.Title != "個人撮影サンプル" {
		t.Fatalf("title = %q", detail.Title)
	}
	if detail.ReleaseDate == nil || detail.ReleaseDate.Format("2006-01-02") != "2026-05-10" {
		t.Fatalf("release date = %+v", detail.ReleaseDate)
	}
	if detail.RuntimeMins == nil || *detail.RuntimeMins != 87 {
		t.Fatalf("runtime = %+v", detail.RuntimeMins)
	}
	if detail.MakerName != "sample seller" {
		t.Fatalf("maker = %q", detail.MakerName)
	}
	if len(detail.CategoryNames) != 2 || detail.CategoryNames[1] != "個人撮影" {
		t.Fatalf("categories = %+v", detail.CategoryNames)
	}
	if len(detail.ActorNames) != 1 || detail.ActorNames[0] != "糸井瑠花" {
		t.Fatalf("actors = %+v", detail.ActorNames)
	}
	if detail.CoverURL != "https://adult.contents.fc2.com/article/1234567/main.jpg" {
		t.Fatalf("cover = %q", detail.CoverURL)
	}
	if len(detail.SampleImageURLs) != 2 || detail.SampleImageURLs[0] != server.URL+"/article/1234567/sample-1.jpg" {
		t.Fatalf("sample images = %+v", detail.SampleImageURLs)
	}
	if detail.SampleMovieURL != "https://adult.contents.fc2.com/article/1234567/sample.mp4" {
		t.Fatalf("sample movie = %q", detail.SampleMovieURL)
	}
}

func TestFC2SearchMovieFromHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("keyword") != "FC2-PPV-1234567" {
			t.Fatalf("keyword = %q", r.URL.Query().Get("keyword"))
		}
		_, _ = w.Write([]byte(`<html><body>
			<a href="/article/1234567/"><img src="/article/1234567/thumb.jpg">個人撮影サンプル FC2-PPV-1234567</a>
			<a href="/article/7654321/">別作品 FC2-PPV-7654321</a>
		</body></html>`))
	}))
	defer server.Close()

	client := NewFC2ClientWithBaseURL(server.URL + "/")
	candidates, err := client.SearchMovie(context.Background(), "fc2ppv001234567")
	if err != nil {
		t.Fatalf("SearchMovie returned error: %v", err)
	}
	if len(candidates) != 2 {
		t.Fatalf("len(candidates) = %d, want 2: %+v", len(candidates), candidates)
	}
	got := candidates[0]
	if got.SourceMovieID != "1234567" || got.DisplayNumber != "FC2-PPV-1234567" || got.NormalizedNumber != "FC2PPV1234567" {
		t.Fatalf("candidate identity = %+v", got)
	}
	if got.Confidence < autoDetailCandidateConfidence {
		t.Fatalf("candidate confidence = %.2f, want auto-selectable", got.Confidence)
	}
	if candidates[1].Confidence >= autoDetailCandidateConfidence {
		t.Fatalf("other candidate confidence = %.2f, want not auto-selectable", candidates[1].Confidence)
	}
}

func TestFC2SearchMovieIgnoresNonFC2Keyword(t *testing.T) {
	client := NewFC2ClientWithBaseURL("http://127.0.0.1:1/")
	candidates, err := client.SearchMovie(context.Background(), "SIVR-397")
	if err != nil {
		t.Fatalf("SearchMovie returned error: %v", err)
	}
	if len(candidates) != 0 {
		t.Fatalf("candidates = %+v, want empty", candidates)
	}
}

func TestFC2FetchMovieDetailFromLiveShapedHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/article/4899130/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><head>
			<title>FC2-PPV-4899130 サイトタイトル | FC2コンテンツマーケット</title>
			<meta property="og:title" content="FC2-PPV-4899130 【赤字覚悟3000pt配布】売り出し中タレントちゃんとハメ撮り。モデル詳細は説明文にて">
			<meta property="og:image" content="https://storage200000.contents.fc2.com/file/377/37634687/1778491868.52.jpg">
			<meta name="twitter:image" content="https://contents-thumbnail2.fc2.com/w262h262/storage200000.contents.fc2.com/file/377/37634687/1778491868.52.jpg">
		</head><body>
			<img src="https://static.fc2.com/contents/images/header/main_logo_new.png" alt="FC2">
			<section class="items_article_wrapper">
				<div class="items_article_MainitemThumb">
					<img src="//contents-thumbnail2.fc2.com/w276/storage200000.contents.fc2.com/file/377/37634687/1778491868.52.jpg">
					<p class="items_article_info">01:09:03</p>
				</div>
				<div class="items_article_headerInfo">
					<h3>【赤字覚悟3000pt配布】<span style="display:none">hidden noise</span>売り出し中タレントちゃんとハメ撮り。</h3>
					<ul><li>by <a href="https://adult.contents.fc2.com/users/peachplum/">よろしくお願いします。</a></li></ul>
					<section class="items_article_TagArea">
						<a class="tag tagTag" href="/search/?tag=a">ハメ撮り</a>
						<a class="tag tagTag" href="/search/?tag=b">素人</a>
					</section>
				</div>
			</section>
		</body></html>`))
	}))
	defer server.Close()

	client := NewFC2ClientWithBaseURL(server.URL + "/")
	detail, err := client.FetchMovieDetail(context.Background(), "fc2-ppv-4899130")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}
	if detail.Title != "【赤字覚悟3000pt配布】売り出し中タレントちゃんとハメ撮り。モデル詳細は説明文にて" {
		t.Fatalf("title = %q", detail.Title)
	}
	if detail.CoverURL != "https://storage200000.contents.fc2.com/file/377/37634687/1778491868.52.jpg" {
		t.Fatalf("cover = %q", detail.CoverURL)
	}
	if detail.CoverThumbURL != "https://contents-thumbnail2.fc2.com/w262h262/storage200000.contents.fc2.com/file/377/37634687/1778491868.52.jpg" {
		t.Fatalf("thumb = %q", detail.CoverThumbURL)
	}
	if detail.RuntimeMins == nil || *detail.RuntimeMins != 69 {
		t.Fatalf("runtime = %+v", detail.RuntimeMins)
	}
	if detail.MakerName != "よろしくお願いします。" {
		t.Fatalf("maker = %q", detail.MakerName)
	}
	if len(detail.CategoryNames) != 2 || detail.CategoryNames[1] != "素人" {
		t.Fatalf("categories = %+v", detail.CategoryNames)
	}
	if looksLikeDefaultImage(detail.CoverURL) || looksLikeDefaultImage(detail.CoverThumbURL) {
		t.Fatalf("default image leaked into detail: %+v", detail)
	}
}

func TestFC2FetchMovieDetailRejectsGenericMarketPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><head>
			<meta property="og:title" content="コンテンツマーケット">
			<meta property="og:image" content="https://adult.contents.fc2.com/sub_top.php?m=image">
		</head><body><img src="https://static.fc2.com/contents/images/header/main_logo_new.png"></body></html>`))
	}))
	defer server.Close()

	client := NewFC2ClientWithBaseURL(server.URL + "/")
	if _, err := client.FetchMovieDetail(context.Background(), "FC2-PPV-1234567"); err == nil {
		t.Fatal("FetchMovieDetail should reject generic FC2 market page")
	}
}
