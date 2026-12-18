package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

const sampleSukebeiRSS = `<rss xmlns:nyaa="https://sukebei.nyaa.si/xmlns/nyaa" version="2.0">
	<channel>
		<title>Sukebei - "SSIS-001" - Torrent File RSS</title>
		<item>
			<title>[HD] SSIS-001 [中文字幕] サンプルタイトル</title>
			<link>https://sukebei.nyaa.si/download/1.torrent</link>
			<pubDate>Tue, 28 Oct 2025 20:19:51 -0000</pubDate>
			<nyaa:seeders>12</nyaa:seeders>
			<nyaa:leechers>3</nyaa:leechers>
			<nyaa:infoHash>AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA</nyaa:infoHash>
			<nyaa:size>6.5 GiB</nyaa:size>
		</item>
		<item>
			<title>SSIS-001 无字幕版本</title>
			<link>https://sukebei.nyaa.si/download/2.torrent</link>
			<pubDate>Mon, 27 Oct 2025 10:00:00 -0000</pubDate>
			<nyaa:seeders>50</nyaa:seeders>
			<nyaa:leechers>5</nyaa:leechers>
			<nyaa:infoHash>BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB</nyaa:infoHash>
			<nyaa:size>800 MiB</nyaa:size>
		</item>
		<item>
			<title>SSIS-002 别的番号</title>
			<nyaa:seeders>99</nyaa:seeders>
			<nyaa:infoHash>CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC</nyaa:infoHash>
			<nyaa:size>1.0 GiB</nyaa:size>
		</item>
	</channel>
</rss>`

func TestParseMagnetSizeBytes(t *testing.T) {
	cases := map[string]int64{
		"6.5 GiB": 6 * 1024 * 1024 * 1024, // truncated float
		"800 MiB": 800 * 1024 * 1024,
		"1.0 GiB": 1024 * 1024 * 1024,
		"bad":     0,
	}
	// compute exact expectations for the float ones
	cases["6.5 GiB"] = int64(6.5 * 1024 * 1024 * 1024)
	for text, want := range cases {
		if got := parseMagnetSizeBytes(text); got != want {
			t.Errorf("parseMagnetSizeBytes(%q) = %d, want %d", text, got, want)
		}
	}
}

func TestParseSukebeiRSS(t *testing.T) {
	items, err := parseSukebeiRSS([]byte(sampleSukebeiRSS), "SSIS-001")
	if err != nil {
		t.Fatalf("parseSukebeiRSS error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("len = %d, want 2 (SSIS-002 must be filtered out)", len(items))
	}
	// cnsub item sorts first despite fewer seeders
	first := items[0]
	if !first.Cnsub || !first.HD {
		t.Fatalf("first item should be cnsub+hd: %+v", first)
	}
	if first.Hash != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("hash = %q", first.Hash)
	}
	if !strings.HasPrefix(first.Magnet, "magnet:?xt=urn:btih:") {
		t.Fatalf("magnet = %q", first.Magnet)
	}
	if first.Seeders != 12 || first.Leechers != 3 {
		t.Fatalf("seeders/leechers = %d/%d", first.Seeders, first.Leechers)
	}
	if first.Size != int64(6.5*1024*1024*1024) || first.SizeText != "6.5 GiB" {
		t.Fatalf("size = %d / %q", first.Size, first.SizeText)
	}
	if first.Source != "sukebei" {
		t.Fatalf("source = %q", first.Source)
	}
	second := items[1]
	if second.Cnsub {
		t.Fatalf("second item should not be cnsub: %+v", second)
	}
	if second.Seeders != 50 {
		t.Fatalf("second seeders = %d", second.Seeders)
	}
}

func TestParseJavdbCliMagnets(t *testing.T) {
	raw := `{"movie_id":"abc123","magnets":[
		{"name":"SSIS-001-C","hash":"DDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDD","size":4096,"hd":true,"cnsub":true},
		{"name":"SSIS-001","hash":"EEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEE","size":2048,"hd":false,"cnsub":false}
	]}`
	items, err := parseJavdbCliMagnets([]byte(raw))
	if err != nil {
		t.Fatalf("parseJavdbCliMagnets error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("len = %d", len(items))
	}
	if items[0].Hash != "dddddddddddddddddddddddddddddddddddddddd" || !items[0].Cnsub {
		t.Fatalf("first = %+v", items[0])
	}
	if items[0].Size != 4096*1024*1024 {
		t.Fatalf("size = %d", items[0].Size)
	}
	if items[0].Source != "javdb" {
		t.Fatalf("source = %q", items[0].Source)
	}
}

func TestMergeMagnetsDedupAndSort(t *testing.T) {
	a := []Magnet{{Hash: "aa", Cnsub: false, Seeders: 1, Source: "javdb"}}
	b := []Magnet{
		{Hash: "aa", Cnsub: true, Seeders: 5, Size: 100, Source: "sukebei"},
		{Hash: "bb", Cnsub: false, Seeders: 9, Size: 200, Source: "sukebei"},
	}
	merged := mergeMagnets(a, b)
	if len(merged) != 2 {
		t.Fatalf("len = %d, want 2", len(merged))
	}
	if merged[0].Hash != "aa" || !merged[0].Cnsub {
		t.Fatalf("merged[0] = %+v (cnsub should be unioned)", merged[0])
	}
	if merged[0].Source != "javdb" {
		t.Fatalf("source should stay from first group: %q", merged[0].Source)
	}
	if merged[1].Hash != "bb" {
		t.Fatalf("merged[1] = %+v", merged[1])
	}
}

func TestDVDCodeFromContentID(t *testing.T) {
	cases := map[string]string{
		"ssis00001":  "SSIS-001",
		"100tv00031": "100TV-031",
		"SSIS-001":   "SSIS-001",
		"":           "",
	}
	for in, want := range cases {
		if got := dvdCodeFromContentID(in); got != want {
			t.Errorf("dvdCodeFromContentID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildMagnetURI(t *testing.T) {
	uri := buildMagnetURI("abc123", "SSIS-001 中文")
	if !strings.HasPrefix(uri, "magnet:?xt=urn:btih:abc123&dn=") {
		t.Fatalf("uri = %q", uri)
	}
	if strings.Contains(uri, "+") || strings.Contains(uri, " ") {
		t.Fatalf("uri should be percent-encoded: %q", uri)
	}
}

func TestGetMagnetsByCodeHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "rss" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(sampleSukebeiRSS))
	}))
	defer srv.Close()

	oldEnabled := magnetRuntime.enabled
	oldBase := magnetRuntime.sukebeiBaseURL
	oldBin := magnetRuntime.javdbCliBin
	oldTTL := magnetRuntime.cacheTTL
	oldJavbus := magnetRuntime.javbusEnabled
	magnetRuntime.enabled = true
	magnetRuntime.sukebeiBaseURL = srv.URL
	magnetRuntime.javdbCliBin = ""
	magnetRuntime.cacheTTL = time.Minute
	magnetRuntime.javbusEnabled = false
	magnetCache.Lock()
	magnetCache.entries = map[string]magnetCacheEntry{}
	magnetCache.Unlock()
	defer func() {
		magnetRuntime.enabled = oldEnabled
		magnetRuntime.sukebeiBaseURL = oldBase
		magnetRuntime.javdbCliBin = oldBin
		magnetRuntime.cacheTTL = oldTTL
		magnetRuntime.javbusEnabled = oldJavbus
		magnetCache.Lock()
		magnetCache.entries = map[string]magnetCacheEntry{}
		magnetCache.Unlock()
	}()

	router := gin.New()
	router.GET("/api/v1/magnets", getMagnetsByCode)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/magnets?code=ssis-001", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var resp struct {
		Code    string   `json:"code"`
		Count   int      `json:"count"`
		Magnets []Magnet `json:"magnets"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Code != "SSIS-001" {
		t.Fatalf("code = %q", resp.Code)
	}
	if resp.Count != 2 || len(resp.Magnets) != 2 {
		t.Fatalf("count = %d, magnets = %d", resp.Count, len(resp.Magnets))
	}
	if !resp.Magnets[0].Cnsub {
		t.Fatalf("first magnet should be cnsub: %+v", resp.Magnets[0])
	}

	// second call should hit the cache (server would still work, but count stays)
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/magnets?code=SSIS-001", nil)
	router.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("cached status = %d", w2.Code)
	}
}

func TestMagnetsDisabledHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldEnabled := magnetRuntime.enabled
	magnetRuntime.enabled = false
	defer func() { magnetRuntime.enabled = oldEnabled }()

	router := gin.New()
	router.GET("/api/v1/magnets", getMagnetsByCode)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/magnets?code=SSIS-001", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
}

func TestGetMagnetsByCodeRequiresCode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldEnabled := magnetRuntime.enabled
	magnetRuntime.enabled = true
	defer func() { magnetRuntime.enabled = oldEnabled }()

	router := gin.New()
	router.GET("/api/v1/magnets", getMagnetsByCode)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/magnets", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

// TestLiveFetchMagnets hits the real sukebei RSS. Enable with MAGNET_LIVE_TEST=1.
func TestLiveFetchMagnets(t *testing.T) {
	if os.Getenv("MAGNET_LIVE_TEST") != "1" {
		t.Skip("set MAGNET_LIVE_TEST=1 to run live magnet test")
	}
	oldBase := magnetRuntime.sukebeiBaseURL
	oldBin := magnetRuntime.javdbCliBin
	oldTTL := magnetRuntime.cacheTTL
	oldJavbus := magnetRuntime.javbusEnabled
	magnetRuntime.sukebeiBaseURL = "https://sukebei.nyaa.si"
	magnetRuntime.javdbCliBin = ""
	magnetRuntime.cacheTTL = time.Minute
	magnetRuntime.javbusEnabled = true
	magnetCache.Lock()
	magnetCache.entries = map[string]magnetCacheEntry{}
	magnetCache.Unlock()
	defer func() {
		magnetRuntime.sukebeiBaseURL = oldBase
		magnetRuntime.javdbCliBin = oldBin
		magnetRuntime.cacheTTL = oldTTL
		magnetRuntime.javbusEnabled = oldJavbus
		magnetCache.Lock()
		magnetCache.entries = map[string]magnetCacheEntry{}
		magnetCache.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	items, err := fetchMagnets(ctx, "SSIS-001")
	if err != nil {
		t.Fatalf("fetchMagnets error: %v", err)
	}
	if len(items) == 0 {
		t.Fatalf("expected magnets for SSIS-001, got 0")
	}
	t.Logf("got %d magnets; first: %s (%s, cnsub=%v)", len(items), items[0].Name, items[0].SizeText, items[0].Cnsub)
	if items[0].Magnet == "" || items[0].Hash == "" {
		t.Fatalf("invalid magnet: %+v", items[0])
	}
}
