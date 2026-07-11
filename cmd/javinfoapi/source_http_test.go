package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestPatchConfigUpdatesSourceProxyURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	restore := setSourceProxyURLForTest("")
	defer restore()

	r := gin.New()
	r.PATCH("/api/v1/config", updateRuntimeConfig)
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/config", strings.NewReader(`{"proxy_url":"http://127.0.0.1:1082"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	if got := getSourceProxyURL(); got != "http://127.0.0.1:1082" {
		t.Fatalf("source proxy url = %q", got)
	}
}

func TestSourceHTTPClientUsesConfiguredProxy(t *testing.T) {
	restore := setSourceProxyURLForTest("")
	defer restore()

	proxyHit := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHit <- r.URL.String()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("proxied"))
	}))
	defer proxy.Close()

	setSourceProxyURL(proxy.URL)
	client := newSourceHTTPClient(2 * time.Second)

	resp, err := client.Get("http://example.test/path")
	if err != nil {
		t.Fatalf("client.Get returned error: %v", err)
	}
	defer resp.Body.Close()

	select {
	case got := <-proxyHit:
		if got != "http://example.test/path" {
			t.Fatalf("proxy saw URL %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("proxy was not used")
	}
}

func TestActressAvatarHealthDefaultClientUsesConfiguredProxy(t *testing.T) {
	restore := setSourceProxyURLForTest("")
	defer restore()

	proxyHit := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHit <- r.URL.String()
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", "1")
		w.WriteHeader(http.StatusOK)
	}))
	defer proxy.Close()
	setSourceProxyURL(proxy.URL)

	result := checkActressAvatarHealth(context.Background(), "http://images.test/avatar.jpg", nil)
	if result.Status != actressAvatarHealthValid {
		t.Fatalf("avatar health status = %q error = %q", result.Status, result.Error)
	}

	select {
	case got := <-proxyHit:
		if got != "http://images.test/avatar.jpg" {
			t.Fatalf("proxy saw URL %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("avatar health request did not use configured proxy")
	}
}

func TestAVBaseClientUsesSourceHTTPClient(t *testing.T) {
	restore := setSourceProxyURLForTest("")
	defer restore()

	proxyHit := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHit <- r.URL.String()
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"pageProps": map[string]any{
				"talent": map[string]any{"id": 1, "name": "name"},
				"works":  []any{},
				"total":  0,
				"page":   1,
			},
		})
	}))
	defer proxy.Close()

	setSourceProxyURL(proxy.URL)
	client := NewAVBaseClientWithBaseURL("http://avbase.test/")
	client.cachedBuildID = "build123"
	client.buildIDUntil = time.Now().Add(time.Hour)
	_, err := client.getTalentFilmographyPage(context.Background(), "name", 1)
	if err != nil {
		t.Fatalf("getTalentFilmographyPage returned error: %v", err)
	}

	select {
	case got := <-proxyHit:
		parsed, err := url.Parse(got)
		if err != nil {
			t.Fatalf("proxy URL parse failed: %v", err)
		}
		if parsed.Host != "avbase.test" {
			t.Fatalf("proxy saw host %q, want avbase.test", parsed.Host)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AVBase client did not use configured proxy")
	}
}
