# FANZA Provider Foundation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add the first non-AVBase runtime source by implementing FANZA/DMM detail/search foundations and wiring FANZA into supplement detail jobs.

**Architecture:** Keep JavInfoApi's source/supplement/resolved layers authoritative. FANZA code emits normalized `MovieDetail` and `MovieSearchCandidate` values; handlers use a small provider factory instead of AVBase-only switches. This first phase supports single-source FANZA jobs and sets up interfaces for later `source=all`.

**Tech Stack:** Go, `net/http`, `encoding/json`, `regexp`, existing `source_http.go` proxy transport, pgx-backed supplement repository, `go test`.

---

## Current Status

Implemented and verified on 2026-05-10:

- Provider factory supports `avbase`, `fanza`, and detail `source=all`.
- FANZA detail and search providers use the configured JavInfoApi source proxy.
- FANZA search uses the working mono DVD search path `/mono/dvd/-/search/...`.
- DMM-style zero-padded search keys such as `UMD001010` are treated as the same movie number as `UMD-1010`.
- Search result items whose image `alt` contains only a title fall back to the DMM `cid`, such as `125umd1010`, to recover `UMD-1010`.
- `source=all` detail jobs now succeed when at least one provider returns a valid detail.
- Verified smoke case: `source=all&source_movie_id=UMD-1010` created job `129`, succeeded, and refreshed the actor resolved output for `糸井瑠花`.

## File Structure

- Modify `models_supplement.go`: add `MovieSearchCandidate` and `SearchProvider`.
- Create `provider_factory.go`: central runtime provider constructors and capability checks.
- Create `provider_fanza.go`: FANZA/DMM source implementation.
- Create `provider_fanza_test.go`: parser and client tests with local HTTP fixtures.
- Modify `handler_supplement.go`: replace AVBase-only detail provider switch with factory and keep filmography AVBase-only.
- Modify `openapi.json`: mark detail source support as `avbase` and `fanza`.

## Task 1: Search Contract And Provider Factory

**Files:**
- Modify: `models_supplement.go`
- Create: `provider_factory.go`
- Test: `provider_factory_test.go`

- [ ] **Step 1: Write the failing factory tests**

Create `provider_factory_test.go`:

```go
package main

import "testing"

func TestNewDetailProviderSupportsAVBaseAndFANZA(t *testing.T) {
    avbase, ok := newDetailProvider("avbase")
    if !ok || avbase == nil || avbase.Source() != "avbase" {
        t.Fatalf("avbase detail provider = (%T, %v)", avbase, ok)
    }
    fanza, ok := newDetailProvider("fanza")
    if !ok || fanza == nil || fanza.Source() != fanzaSourceName {
        t.Fatalf("fanza detail provider = (%T, %v)", fanza, ok)
    }
}

func TestNewSearchProviderSupportsFANZA(t *testing.T) {
    provider, ok := newSearchProvider("fanza")
    if !ok || provider == nil || provider.Source() != fanzaSourceName {
        t.Fatalf("fanza search provider = (%T, %v)", provider, ok)
    }
    if provider, ok := newSearchProvider("avbase"); ok || provider != nil {
        t.Fatalf("avbase search provider = (%T, %v), want unsupported", provider, ok)
    }
}
```

- [ ] **Step 2: Run test to verify it fails**

Run:

```bash
go test -count=1 -run 'TestNew(Detail|Search)Provider'
```

Expected: fail with `undefined: fanzaSourceName`, `undefined: newSearchProvider`, or missing FANZA provider.

- [ ] **Step 3: Add contract and factory**

In `models_supplement.go`, after `MovieDetail`, add:

```go
type MovieSearchCandidate struct {
    Source           string
    SourceMovieID    string
    SourceURL        string
    RawNumber        string
    NormalizedNumber string
    DisplayNumber    string
    Title            string
    ReleaseDate      *time.Time
    CoverURL         string
    Confidence       float64
    RawData          json.RawMessage
}
```

After `DetailProvider`, add:

```go
type SearchProvider interface {
    Source() string
    SearchMovie(ctx context.Context, keyword string) ([]MovieSearchCandidate, error)
}
```

Create `provider_factory.go`:

```go
package main

import "strings"

func normalizeSourceName(source string) string {
    return strings.ToLower(strings.TrimSpace(source))
}

func newFilmographyProvider(source string) (FilmographyProvider, bool) {
    switch normalizeSourceName(source) {
    case avbaseSourceName:
        return NewAVBaseClient(), true
    default:
        return nil, false
    }
}

func newDetailProvider(source string) (DetailProvider, bool) {
    switch normalizeSourceName(source) {
    case avbaseSourceName:
        return NewAVBaseClient(), true
    case fanzaSourceName:
        return NewFANZAClient(), true
    default:
        return nil, false
    }
}

func newSearchProvider(source string) (SearchProvider, bool) {
    switch normalizeSourceName(source) {
    case fanzaSourceName:
        return NewFANZAClient(), true
    default:
        return nil, false
    }
}
```

- [ ] **Step 4: Remove duplicate local factory**

Delete the existing `newDetailProvider` function from `handler_supplement.go`.

- [ ] **Step 5: Run tests**

Run:

```bash
go test -count=1 -run 'TestNew(Detail|Search)Provider'
```

Expected: pass once `provider_fanza.go` exists in Task 2.

## Task 2: FANZA Detail Provider

**Files:**
- Create: `provider_fanza.go`
- Create/modify: `provider_fanza_test.go`

- [ ] **Step 1: Write failing detail parser test**

Create `provider_fanza_test.go` with:

```go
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
}
```

- [ ] **Step 2: Run test to verify it fails**

Run:

```bash
go test -count=1 -run TestFANZAFetchMovieDetailFromMonoHTML
```

Expected: fail with `undefined: NewFANZAClientWithBaseURL`.

- [ ] **Step 3: Implement minimal FANZA client**

Create `provider_fanza.go` with:

```go
package main

import (
    "context"
    "encoding/json"
    "fmt"
    "io"
    "net/http"
    "net/url"
    "regexp"
    "strconv"
    "strings"
    "time"
)

const fanzaSourceName = "fanza"

type FANZAClient struct {
    baseURL    string
    httpClient *http.Client
}

func NewFANZAClient() *FANZAClient {
    return NewFANZAClientWithBaseURL("https://www.dmm.co.jp/")
}

func NewFANZAClientWithBaseURL(baseURL string) *FANZAClient {
    return &FANZAClient{
        baseURL:    strings.TrimRight(baseURL, "/") + "/",
        httpClient: newSourceHTTPClient(),
    }
}

func (c *FANZAClient) Source() string { return fanzaSourceName }
```

Then add helpers and `FetchMovieDetail` to request `/mono/dvd/-/detail/=/cid=<id>/`, parse simple HTML table labels, and return `MovieDetail`.

- [ ] **Step 4: Run detail test**

Run:

```bash
go test -count=1 -run TestFANZAFetchMovieDetailFromMonoHTML
```

Expected: pass.

## Task 3: FANZA Search Provider

**Files:**
- Modify: `provider_fanza.go`
- Modify: `provider_fanza_test.go`

- [ ] **Step 1: Write failing search test**

Add to `provider_fanza_test.go`:

```go
func TestFANZASearchMovieFromSimpleHTML(t *testing.T) {
    server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if r.URL.Path != "/search/=/searchstr=UMD1010/limit=120/sort=date/" {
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
}
```

- [ ] **Step 2: Run test to verify it fails**

Run:

```bash
go test -count=1 -run TestFANZASearchMovieFromSimpleHTML
```

Expected: fail with missing `SearchMovie` behavior.

- [ ] **Step 3: Implement minimal search**

In `provider_fanza.go`, implement `SearchMovie(ctx, keyword)` using MetaTube's keyword pattern:

```text
UMD-1010 -> UMD001010 first, then UMD1010 fallback
```

For the first implementation, parse ordinary search HTML anchors pointing to `/detail/=/cid=.../`. Extract ID, number, title, thumb, and release date when visible.

- [ ] **Step 4: Run search test**

Run:

```bash
go test -count=1 -run TestFANZASearchMovieFromSimpleHTML
```

Expected: pass.

## Task 4: Handler And OpenAPI Wiring

**Files:**
- Modify: `handler_supplement.go`
- Modify: `openapi.json`
- Test: `supplement_jobs_test.go`

- [ ] **Step 1: Update handler tests**

In `supplement_jobs_test.go`, add a test that `source=fanza` is accepted by detail job creation:

```go
func TestCreateSupplementMovieDetailJobAcceptsFANZA(t *testing.T) {
    pool = nil
    r := gin.New()
    r.POST("/detail/jobs", createSupplementMovieDetailJob)
    req := httptest.NewRequest(http.MethodPost, "/detail/jobs?source=fanza&source_movie_id=125umd1010", nil)
    w := httptest.NewRecorder()
    r.ServeHTTP(w, req)
    if w.Code == http.StatusBadRequest {
        t.Fatalf("fanza should be a supported detail source, got %d: %s", w.Code, w.Body.String())
    }
}
```

If this test cannot run without a database, replace it with a narrower factory test from Task 1 and keep handler behavior covered by existing unsupported-source tests.

- [ ] **Step 2: Update OpenAPI text**

In `openapi.json`, change detail endpoint descriptions from `当前支持 avbase` to `当前支持 avbase、fanza`.

- [ ] **Step 3: Run targeted tests**

Run:

```bash
go test -count=1 -run 'TestNew(Detail|Search)Provider|TestFANZA|TestSupplementMovieDetail'
```

Expected: pass.

## Task 5: Verification

**Files:**
- All modified Go files
- `openapi.json`

- [ ] **Step 1: Run all Go tests**

Run:

```bash
go test -count=1 ./...
```

Expected: pass.

- [ ] **Step 2: Restart local JavInfoApi**

Run:

```bash
lsof -nP -iTCP:8080 -sTCP:LISTEN
kill <pid>
go run .
```

Expected: server starts on `0.0.0.0:18080`.

- [ ] **Step 3: Reapply proxy**

Run:

```bash
curl -s -X PATCH http://localhost:18080/api/v1/config \
  -H 'Content-Type: application/json' \
  --data '{"proxy_url":"http://127.0.0.1:1082"}'
```

Expected: `{"proxy_url":"http://127.0.0.1:1082","success":true}`.

- [ ] **Step 4: Smoke test FANZA detail job**

Run:

```bash
curl -s -X POST 'http://localhost:18080/api/v1/supplement/movies/detail/jobs?source=fanza&source_movie_id=125umd1010'
```

Expected: returns a job id or a provider/network error recorded in the job, not `unsupported detail source`.

## Self-Review

- Spec coverage: this plan implements Phase 1 provider factory, FANZA detail/search, OpenAPI text, and runtime smoke checks.
- Deferred by design: field resolver refactor, MGStage/JavBus/Jav321, and diagnostics endpoints are later phases. `source=all` was pulled forward during implementation.
- Placeholder scan: no open placeholders remain.
- Type consistency: `MovieSearchCandidate`, `SearchProvider`, `FANZAClient`, and `fanzaSourceName` are introduced before use.
