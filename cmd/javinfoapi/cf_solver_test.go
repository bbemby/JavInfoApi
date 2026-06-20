package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLooksLikeCloudflareChallenge(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"just a moment", 503, "<title>Just a moment...</title>", true},
		{"challenge platform", 403, `<script src="/cdn-cgi/challenge-platform/x">`, true},
		{"403 cloudflare attention", 403, "Attention Required! | Cloudflare", true},
		{"normal page", 200, "<html><body>real content</body></html>", false},
		{"404 no cf", 404, "not found", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := looksLikeCloudflareChallenge(tc.status, []byte(tc.body)); got != tc.want {
				t.Fatalf("looksLikeCloudflareChallenge(%d, %q) = %v, want %v", tc.status, tc.body, got, tc.want)
			}
		})
	}
}

// newFlareSolverrStub serves a minimal FlareSolverr that hands back solvedHTML
// for request.get and acks sessions.create.
func newFlareSolverrStub(t *testing.T, solvedHTML, finalURL string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req flareSolverrRequest
		_ = json.Unmarshal(raw, &req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Cmd {
		case "sessions.create":
			_ = json.NewEncoder(w).Encode(flareSolverrResponse{Status: "ok"})
		case "request.get":
			_ = json.NewEncoder(w).Encode(flareSolverrResponse{
				Status: "ok",
				Solution: flareSolverrSolution{
					URL:      finalURL,
					Status:   200,
					Response: solvedHTML,
				},
			})
		default:
			http.Error(w, "unexpected cmd", http.StatusBadRequest)
		}
	}))
}

func TestCFSolverReapIfIdleDestroysSession(t *testing.T) {
	var destroyed bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req flareSolverrRequest
		_ = json.Unmarshal(raw, &req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Cmd {
		case "sessions.create":
			_ = json.NewEncoder(w).Encode(flareSolverrResponse{Status: "ok"})
		case "request.get":
			_ = json.NewEncoder(w).Encode(flareSolverrResponse{
				Status:   "ok",
				Solution: flareSolverrSolution{URL: "https://example.com/", Status: 200, Response: "<html>ok</html>"},
			})
		case "sessions.destroy":
			destroyed = true
			_ = json.NewEncoder(w).Encode(flareSolverrResponse{Status: "ok"})
		default:
			http.Error(w, "unexpected cmd", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	restore := setSourceCFSolverURLForTest(server.URL)
	defer restore()

	// Establish the session.
	if _, _, err := fetchViaCFSolver(context.Background(), "https://example.com/", ""); err != nil {
		t.Fatalf("fetchViaCFSolver: %v", err)
	}

	// Fresh session must not be reaped.
	cfSolverReapIfIdle(context.Background())
	if destroyed {
		t.Fatal("session destroyed while still fresh")
	}

	// Age it past the TTL: the reaper destroys it and clears the created flag.
	cfSolverSession.Lock()
	cfSolverSession.lastUsed = time.Now().Add(-2 * cfSolverIdleTTL)
	cfSolverSession.Unlock()
	cfSolverReapIfIdle(context.Background())
	if !destroyed {
		t.Fatal("expected sessions.destroy after idle TTL")
	}
	cfSolverSession.Lock()
	created := cfSolverSession.created
	cfSolverSession.Unlock()
	if created {
		t.Fatal("expected session marked not-created after reap")
	}
}

func TestCFSolverForwardsSourceProxy(t *testing.T) {
	var sawProxy string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req flareSolverrRequest
		_ = json.Unmarshal(raw, &req)
		if req.Proxy != nil && req.Proxy.URL != "" {
			sawProxy = req.Proxy.URL
		}
		w.Header().Set("Content-Type", "application/json")
		if req.Cmd == "sessions.create" {
			_ = json.NewEncoder(w).Encode(flareSolverrResponse{Status: "ok"})
			return
		}
		_ = json.NewEncoder(w).Encode(flareSolverrResponse{
			Status:   "ok",
			Solution: flareSolverrSolution{URL: "https://example.com/", Status: 200, Response: "<html>ok</html>"},
		})
	}))
	defer server.Close()

	restoreSolver := setSourceCFSolverURLForTest(server.URL)
	defer restoreSolver()
	restoreProxy := setSourceProxyURLForTest("http://proxy.local:1082")
	defer restoreProxy()

	if _, _, err := fetchViaCFSolver(context.Background(), "https://example.com/", ""); err != nil {
		t.Fatalf("fetchViaCFSolver: %v", err)
	}
	if sawProxy != "http://proxy.local:1082" {
		t.Fatalf("solver did not receive source proxy, saw %q", sawProxy)
	}
}

func TestJavLibraryFetchFallsBackToCFSolver(t *testing.T) {
	// Origin always answers with a Cloudflare interstitial.
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("<title>Just a moment...</title><div id=\"cf-challenge-running\"></div>"))
	}))
	defer origin.Close()

	detailURL := origin.URL + "/ja/?v=javliabc123"
	solver := newFlareSolverrStub(t, javLibraryFixtureHTML(), detailURL)
	defer solver.Close()

	restore := setSourceCFSolverURLForTest(solver.URL)
	defer restore()

	client := NewJavLibraryClientWithBaseURL(origin.URL + "/ja/")
	detail, err := client.FetchMovieDetail(context.Background(), "javliabc123")
	if err != nil {
		t.Fatalf("FetchMovieDetail through CF solver returned error: %v", err)
	}
	if detail.DisplayNumber != "SIVR-397" {
		t.Fatalf("expected solved page parsed, got number %q", detail.DisplayNumber)
	}
	if !strings.Contains(detail.Title, "糸井瑠花") {
		t.Fatalf("expected solved title, got %q", detail.Title)
	}
}

func TestJavLibraryFetchBlockedWithoutSolver(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("<title>Just a moment...</title>"))
	}))
	defer origin.Close()

	restore := setSourceCFSolverURLForTest("")
	defer restore()

	client := NewJavLibraryClientWithBaseURL(origin.URL + "/ja/")
	_, err := client.FetchMovieDetail(context.Background(), "javliabc123")
	if err == nil {
		t.Fatal("expected cloudflare challenge error when no solver configured")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "cloudflare") {
		t.Fatalf("expected cloudflare error, got %v", err)
	}
}
