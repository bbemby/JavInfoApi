package main

// Cloudflare challenge solver via FlareSolverr, with session reuse.
//
// javlibrary / javbus and similar sources sit behind Cloudflare and answer with
// a "Just a moment..." interstitial; plain net/http (even with a spoofed
// User-Agent) cannot pass the JS challenge. When a FlareSolverr URL is
// configured we hand the request to a headless-Chrome FlareSolverr container
// (the same one JavHub's streaming module already runs in compose) and read the
// solved HTML back.
//
// Session reuse: we create one long-lived FlareSolverr session and attach its id
// to every request, so FlareSolverr keeps the same browser + cf_clearance cookie
// instead of cold-starting Chrome each time. The session is rebuilt
// transparently when FlareSolverr restarts or expires.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

var sourceCFSolverState = struct {
	sync.RWMutex
	url string
}{}

func setSourceCFSolverURL(solverURL string) {
	sourceCFSolverState.Lock()
	defer sourceCFSolverState.Unlock()
	sourceCFSolverState.url = strings.TrimSpace(solverURL)
}

func getSourceCFSolverURL() string {
	sourceCFSolverState.RLock()
	defer sourceCFSolverState.RUnlock()
	return sourceCFSolverState.url
}

func setSourceCFSolverURLForTest(solverURL string) func() {
	previous := getSourceCFSolverURL()
	setSourceCFSolverURL(solverURL)
	cfSolverSession.reset()
	return func() {
		setSourceCFSolverURL(previous)
		cfSolverSession.reset()
	}
}

const cfSolverSessionID = "javinfo-default"

type cfSolverSessionState struct {
	sync.Mutex
	created  bool
	lastUsed time.Time
}

func (s *cfSolverSessionState) reset() {
	s.Lock()
	s.created = false
	s.Unlock()
}

// cfSolverIdleTTL: after this long without a CF request we destroy the
// FlareSolverr session, which closes its headless-Chrome browser and releases
// ~1GB on the host. Scraping is bursty (cron / on-demand), so the browser sits
// idle most of the time; the next request recreates the session lazily. The TTL
// is comfortably longer than the gap between pages within one scrape run, so it
// never reaps mid-run.
const cfSolverIdleTTL = 5 * time.Minute

var cfSolverSession = &cfSolverSessionState{}

type flareSolverrProxy struct {
	URL string `json:"url"`
}

type flareSolverrRequest struct {
	Cmd        string             `json:"cmd"`
	URL        string             `json:"url,omitempty"`
	Session    string             `json:"session,omitempty"`
	MaxTimeout int                `json:"maxTimeout,omitempty"`
	Headers    map[string]string  `json:"headers,omitempty"`
	Proxy      *flareSolverrProxy `json:"proxy,omitempty"`
}

type flareSolverrSolution struct {
	URL      string `json:"url"`
	Status   int    `json:"status"`
	Response string `json:"response"`
}

type flareSolverrResponse struct {
	Status   string               `json:"status"`
	Message  string               `json:"message"`
	Solution flareSolverrSolution `json:"solution"`
}

// looksLikeCloudflareChallenge reports whether a response is a Cloudflare
// interstitial rather than the real page, so a caller can decide to retry it
// through the CF solver.
func looksLikeCloudflareChallenge(status int, body []byte) bool {
	lowered := strings.ToLower(string(body))
	if strings.Contains(lowered, "just a moment") ||
		strings.Contains(lowered, "cf-browser-verification") ||
		strings.Contains(lowered, "challenge-platform") ||
		strings.Contains(lowered, "_cf_chl_opt") ||
		strings.Contains(lowered, "cf-challenge") {
		return true
	}
	// 403/503 with Cloudflare branding in an otherwise tiny body is the classic
	// "attention required" / managed-challenge shape.
	if (status == http.StatusForbidden || status == http.StatusServiceUnavailable) &&
		strings.Contains(lowered, "cloudflare") {
		return true
	}
	return false
}

func cfSolverHTTPTimeout(maxTimeoutMS int) time.Duration {
	// FlareSolverr drives a real browser; leave headroom over its own budget.
	d := time.Duration(maxTimeoutMS)*time.Millisecond + 10*time.Second
	if d < 30*time.Second {
		return 30 * time.Second
	}
	return d
}

func cfSolverEnsureSession(ctx context.Context, client *http.Client, solverURL string) bool {
	cfSolverSession.Lock()
	defer cfSolverSession.Unlock()
	if cfSolverSession.created {
		cfSolverSession.lastUsed = time.Now()
		return true
	}
	createReq := flareSolverrRequest{
		Cmd:     "sessions.create",
		Session: cfSolverSessionID,
	}
	// Launch the solver's browser through the same proxy the direct fetches use,
	// so it egresses from a routable (e.g. non-blocked / correct-geo) exit. Set at
	// session-create time because the browser binds its proxy when it launches.
	if proxy := getSourceProxyURL(); proxy != "" {
		createReq.Proxy = &flareSolverrProxy{URL: proxy}
	}
	resp, err := cfSolverPost(ctx, client, solverURL, createReq)
	if err != nil {
		return false
	}
	if resp.Status != "ok" {
		// "session already exists" means a previous run left it around — reuse it.
		if strings.Contains(strings.ToLower(resp.Message), "already exists") {
			cfSolverSession.created = true
			cfSolverSession.lastUsed = time.Now()
			return true
		}
		return false
	}
	cfSolverSession.created = true
	cfSolverSession.lastUsed = time.Now()
	return true
}

// cfSolverReapIfIdle destroys the long-lived FlareSolverr session once it has
// been idle past cfSolverIdleTTL, freeing the headless browser's memory. Holds
// the session mutex across the destroy so it serializes with ensureSession (the
// next request simply recreates the session). Safe to call when no session
// exists or no solver is configured.
func cfSolverReapIfIdle(ctx context.Context) {
	solverURL := getSourceCFSolverURL()
	cfSolverSession.Lock()
	defer cfSolverSession.Unlock()
	if !cfSolverSession.created || time.Since(cfSolverSession.lastUsed) < cfSolverIdleTTL {
		return
	}
	if solverURL != "" {
		client := &http.Client{Timeout: 30 * time.Second}
		_, _ = cfSolverPost(ctx, client, solverURL, flareSolverrRequest{
			Cmd:     "sessions.destroy",
			Session: cfSolverSessionID,
		})
	}
	cfSolverSession.created = false
}

// startCFSolverIdleReaper runs cfSolverReapIfIdle on a ticker until ctx is done.
func startCFSolverIdleReaper(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cfSolverReapIfIdle(ctx)
			}
		}
	}()
}

func cfSolverPost(ctx context.Context, client *http.Client, solverURL string, payload flareSolverrRequest) (flareSolverrResponse, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return flareSolverrResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, solverURL, bytes.NewReader(body))
	if err != nil {
		return flareSolverrResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return flareSolverrResponse{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, avbaseMaxResponseBytes+1))
	if err != nil {
		return flareSolverrResponse{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return flareSolverrResponse{}, errors.New("flaresolverr http status: " + resp.Status)
	}
	var parsed flareSolverrResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return flareSolverrResponse{}, err
	}
	return parsed, nil
}

// fetchViaCFSolver fetches a Cloudflare-protected page through FlareSolverr.
// Returns the solved HTML and the final URL. Errors when no solver is
// configured or the solve fails, so callers keep their original error path.
func fetchViaCFSolver(ctx context.Context, targetURL, referer string) ([]byte, string, error) {
	solverURL := getSourceCFSolverURL()
	if solverURL == "" {
		return nil, "", errors.New("cf solver not configured")
	}

	const maxTimeoutMS = 60_000
	client := &http.Client{Timeout: cfSolverHTTPTimeout(maxTimeoutMS)}

	base := flareSolverrRequest{
		Cmd:        "request.get",
		URL:        targetURL,
		MaxTimeout: maxTimeoutMS,
	}
	if strings.TrimSpace(referer) != "" {
		base.Headers = map[string]string{"Referer": referer}
	}
	// Redundant with the session's proxy, but harmless and covers the sessionless
	// fallback path.
	if proxy := getSourceProxyURL(); proxy != "" {
		base.Proxy = &flareSolverrProxy{URL: proxy}
	}

	// Two attempts: reuse the session; if FlareSolverr lost it (restart/expiry)
	// reset and let the second attempt recreate it.
	for attempt := 0; attempt < 2; attempt++ {
		if !cfSolverEnsureSession(ctx, client, solverURL) {
			return nil, "", errors.New("flaresolverr session unavailable")
		}
		payload := base
		payload.Session = cfSolverSessionID
		resp, err := cfSolverPost(ctx, client, solverURL, payload)
		if err != nil {
			return nil, "", err
		}
		if resp.Status != "ok" {
			if attempt == 0 && strings.Contains(strings.ToLower(resp.Message), "session") {
				cfSolverSession.reset()
				continue
			}
			return nil, "", errors.New("flaresolverr non-ok: " + resp.Message)
		}
		if resp.Solution.Status < 200 || resp.Solution.Status >= 300 {
			return nil, resp.Solution.URL, errors.New("cf solver upstream status " + http.StatusText(resp.Solution.Status))
		}
		return []byte(resp.Solution.Response), firstNonEmpty(resp.Solution.URL, targetURL), nil
	}
	return nil, "", errors.New("flaresolverr request failed")
}
