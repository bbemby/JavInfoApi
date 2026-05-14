# Multi-Source Provider Expansion Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Expand JavInfoApi from AVBase + FANZA foundations into a broader multi-source completion system with source capability roles, reusable number matching, and provider diagnostics.

**Architecture:** Keep AVBase as the first catalogue provider for actress filmography ("鸡": movie list discovery) and use FANZA/MGStage/JavBus/Jav321/JavLibrary-style providers primarily as field completion providers ("蛋": movie details and missing fields). Each provider returns normalized `MovieDetail` or `MovieSearchCandidate` values, and the repository/resolved layer remains the only place that merges fields for JavHub.

**Tech Stack:** Go, `net/http`, existing `source_http.go` proxy client, provider fixture tests with `httptest`, pgx supplement repository, `go test`.

---

## Source Roles

- `avbase`: catalogue + detail. Best for actress filmography and source identities; detail parser remains useful but can 404 for bare DVD IDs.
- `fanza`: detail + search. Best for DVD content IDs, covers, runtime, maker/label/series, actor names, and release metadata when mono DVD pages exist.
- `mgstage`: detail + search. Best for MGStage/Prestige-family products and official image/runtime/maker fields.
- `javbus`: detail + search. Good broad fallback for tags, cover, related identities, and magnets later; detail fields may need confidence below official sources.
- `jav321`: detail + search. Good fallback for cover/title/runtime/maker/category when official sources miss.
- `javlibrary`: detail + search. Useful for broad DVD lookup and titles/categories, but lower confidence for structured maker/series data.

## File Structure

- Modify `models_supplement.go`: add provider capability metadata structs.
- Modify `provider_factory.go`: register provider descriptors instead of hard-coded source slices.
- Create `provider_capabilities_test.go`: source role and ordering tests.
- Modify `movie_detail_all_service.go`: use provider capabilities for direct/search execution and response diagnostics.
- Create `movie_detail_all_service_capabilities_test.go`: `source=all` orchestration tests.
- Create `provider_mgstage.go` and `provider_mgstage_test.go`: MGStage detail/search provider.
- Create `provider_javbus.go` and `provider_javbus_test.go`: JavBus detail/search provider.
- Create `provider_jav321.go` and `provider_jav321_test.go`: Jav321 detail/search provider.
- Modify `repository_supplement.go`: add source-aware field priority resolver.
- Create `field_resolver_test.go`: field priority and confidence tests.
- Modify `openapi.json` and `API.md`: document supported sources and diagnostics fields.

## Task 1: Provider Capability Registry

**Files:**
- Modify: `models_supplement.go`
- Modify: `provider_factory.go`
- Test: `provider_capabilities_test.go`

- [x] **Step 1: Write the failing capability tests**

Create `provider_capabilities_test.go`:

```go
package main

import "testing"

func TestProviderCapabilitiesDeclareCatalogueAndDetailRoles(t *testing.T) {
	caps := providerCapabilities()

	if !caps[avbaseSourceName].SupportsFilmography || !caps[avbaseSourceName].SupportsDetail {
		t.Fatalf("avbase capabilities = %+v, want filmography and detail", caps[avbaseSourceName])
	}
	if !caps[fanzaSourceName].SupportsSearch || !caps[fanzaSourceName].SupportsDetail || caps[fanzaSourceName].SupportsFilmography {
		t.Fatalf("fanza capabilities = %+v, want search/detail only", caps[fanzaSourceName])
	}
}

func TestAllDetailProviderSourcesUseCapabilityOrder(t *testing.T) {
	got := allDetailProviderSources()
	want := []string{avbaseSourceName, fanzaSourceName, mgstageSourceName, javbusSourceName, jav321SourceName, javlibrarySourceName}
	if len(got) != len(want) {
		t.Fatalf("sources = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sources[%d] = %q, want %q; all = %+v", i, got[i], want[i], got)
		}
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run:

```bash
go test -count=1 -run 'TestProviderCapabilities|TestAllDetailProviderSources'
```

Expected: fail with undefined capability helpers or new source constants.

- [x] **Step 3: Add provider capability structs**

In `models_supplement.go`, add:

```go
type ProviderCapability struct {
	Source              string
	SupportsFilmography bool
	SupportsSearch      bool
	SupportsDetail      bool
	FieldPriority        int
}
```

In `provider_factory.go`, add source constants and registry:

```go
const (
	mgstageSourceName    = "mgstage"
	javbusSourceName     = "javbus"
	jav321SourceName     = "jav321"
	javlibrarySourceName = "javlibrary"
)

func providerCapabilityList() []ProviderCapability {
	return []ProviderCapability{
		{Source: avbaseSourceName, SupportsFilmography: true, SupportsDetail: true, FieldPriority: 80},
		{Source: fanzaSourceName, SupportsSearch: true, SupportsDetail: true, FieldPriority: 95},
		{Source: mgstageSourceName, SupportsSearch: true, SupportsDetail: true, FieldPriority: 90},
		{Source: javbusSourceName, SupportsSearch: true, SupportsDetail: true, FieldPriority: 70},
		{Source: jav321SourceName, SupportsSearch: true, SupportsDetail: true, FieldPriority: 65},
		{Source: javlibrarySourceName, SupportsSearch: true, SupportsDetail: true, FieldPriority: 60},
	}
}

func providerCapabilities() map[string]ProviderCapability {
	out := map[string]ProviderCapability{}
	for _, capability := range providerCapabilityList() {
		out[capability.Source] = capability
	}
	return out
}
```

- [x] **Step 4: Update source list helpers**

Replace `allDetailProviderSources` and `allSearchProviderSources` with registry-driven versions:

```go
func allDetailProviderSources() []string {
	var sources []string
	for _, capability := range providerCapabilityList() {
		if capability.SupportsDetail {
			sources = append(sources, capability.Source)
		}
	}
	return sources
}

func allSearchProviderSources() []string {
	var sources []string
	for _, capability := range providerCapabilityList() {
		if capability.SupportsSearch {
			sources = append(sources, capability.Source)
		}
	}
	return sources
}
```

- [x] **Step 5: Run test to verify it passes**

Run:

```bash
go test -count=1 -run 'TestProviderCapabilities|TestAllDetailProviderSources'
```

Expected: tests pass.

## Task 2: Source=All Diagnostics

**Files:**
- Modify: `models_supplement.go`
- Modify: `movie_detail_all_service.go`
- Test: `movie_detail_all_service_capabilities_test.go`
- Modify: `openapi.json`
- Modify: `API.md`

- [x] **Step 1: Write failing diagnostics test**

Create `movie_detail_all_service_capabilities_test.go`:

```go
package main

import (
	"context"
	"testing"
)

func TestMovieDetailAllServiceReportsSkippedUnavailableProviders(t *testing.T) {
	service := NewMovieDetailAllService(
		&fakeMovieDetailStore{},
		[]DetailProvider{&fakeDetailProvider{source: fanzaSourceName}},
		nil,
	)

	result, err := service.EnrichMovie(context.Background(), "UMD-1010")
	if err != nil {
		t.Fatalf("EnrichMovie returned error: %v", err)
	}
	if result.ProviderStatus[fanzaSourceName] != "succeeded" {
		t.Fatalf("provider status = %+v, want fanza succeeded", result.ProviderStatus)
	}
	if result.ProviderStatus[avbaseSourceName] != "unavailable" {
		t.Fatalf("provider status = %+v, want avbase unavailable", result.ProviderStatus)
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run:

```bash
go test -count=1 -run TestMovieDetailAllServiceReportsSkippedUnavailableProviders
```

Expected: fail with missing `ProviderStatus` field.

- [x] **Step 3: Add diagnostics field**

In `models_supplement.go`, extend `MovieDetailResult`:

```go
ProviderStatus map[string]string `json:"provider_status,omitempty"`
```

In `movie_detail_all_service.go`, initialize and populate:

```go
summary := &MovieDetailResult{
	Source:         allSourceName,
	SourceMovieID:  sourceMovieID,
	Details:        []MovieDetailProviderResult{},
	ProviderStatus: map[string]string{},
}
for _, source := range allDetailProviderSources() {
	if _, ok := s.detailProviders[source]; !ok {
		summary.ProviderStatus[source] = "unavailable"
	}
}
```

When a provider succeeds, set `summary.ProviderStatus[taskResult.source] = "succeeded"`. When it fails, set `summary.ProviderStatus[taskResult.source] = "failed"`.

- [x] **Step 4: Update API docs**

Add `provider_status` to `MovieDetailResult` in `openapi.json` and document that values are `succeeded`, `failed`, or `unavailable`.

- [x] **Step 5: Run diagnostics tests**

Run:

```bash
go test -count=1 -run 'TestMovieDetailAllService'
```

Expected: tests pass.

## Task 3: MGStage Provider

**Files:**
- Create: `provider_mgstage.go`
- Create: `provider_mgstage_test.go`
- Modify: `provider_factory.go`

- [x] **Step 1: Write failing detail fixture test**

Create `provider_mgstage_test.go`:

```go
package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMGStageFetchMovieDetailFromHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/product/product_detail/UMD-1010/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><body>
			<h1>妹が会社のイベントで同僚と上京してきた</h1>
			<img src="/images/umd1010.jpg" id="EnlargeImage">
			<table>
				<tr><th>品番：</th><td>UMD-1010</td></tr>
				<tr><th>発売日：</th><td>2026/07/08</td></tr>
				<tr><th>収録時間：</th><td>120min</td></tr>
				<tr><th>メーカー：</th><td>LEO</td></tr>
				<tr><th>出演：</th><td>糸井瑠花</td></tr>
			</table>
		</body></html>`))
	}))
	defer server.Close()

	client := NewMGStageClientWithBaseURL(server.URL + "/")
	detail, err := client.FetchMovieDetail(context.Background(), "UMD-1010")
	if err != nil {
		t.Fatalf("FetchMovieDetail returned error: %v", err)
	}
	if detail.Source != mgstageSourceName || detail.DisplayNumber != "UMD-1010" || detail.NormalizedNumber != "UMD1010" {
		t.Fatalf("identity = %+v", detail)
	}
	if detail.RuntimeMins == nil || *detail.RuntimeMins != 120 {
		t.Fatalf("runtime = %+v", detail.RuntimeMins)
	}
	if detail.MakerName != "LEO" || len(detail.ActorNames) != 1 || detail.ActorNames[0] != "糸井瑠花" {
		t.Fatalf("fields = %+v", detail)
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run:

```bash
go test -count=1 -run TestMGStageFetchMovieDetailFromHTML
```

Expected: fail with undefined MGStage client.

- [x] **Step 3: Implement minimal provider**

Create `provider_mgstage.go` with an `MGStageClient` mirroring `FANZAClient`: source name `mgstage`, proxy-aware `newSourceHTTPClient`, detail URL `/product/product_detail/<dvd-id>/`, table field parsing, cover absolute URL handling, runtime/date parsing, and `SearchMovie` returning candidates from links that include `/product/product_detail/`.

- [x] **Step 4: Register provider**

In `provider_factory.go`, add:

```go
case mgstageSourceName:
	return NewMGStageClient(), true
```

to both `newDetailProvider` and `newSearchProvider`.

- [x] **Step 5: Run provider tests**

Run:

```bash
go test -count=1 -run 'TestMGStage|TestNew(Detail|Search)Provider|TestProviderCapabilities'
```

Expected: tests pass.

## Task 4: Field Resolver Priority

**Files:**
- Modify: `repository_supplement.go`
- Create: `field_resolver_test.go`

- [x] **Step 1: Write failing field priority unit test**

Create `field_resolver_test.go`:

```go
package main

import "testing"

func TestSelectSupplementFieldPrefersHigherPrioritySource(t *testing.T) {
	values := []SupplementFieldCandidate{
		{Source: javbusSourceName, Value: "javbus cover", Confidence: 0.85},
		{Source: fanzaSourceName, Value: "fanza cover", Confidence: 0.85},
	}
	got := selectSupplementFieldValue("cover_url", values)
	if got != "fanza cover" {
		t.Fatalf("selected = %q, want fanza cover", got)
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run:

```bash
go test -count=1 -run TestSelectSupplementFieldPrefersHigherPrioritySource
```

Expected: fail with undefined resolver types/functions.

- [x] **Step 3: Add resolver helpers**

Add a small pure helper near repository supplement field handling:

```go
type SupplementFieldCandidate struct {
	Source     string
	Value      string
	Confidence float64
}

func selectSupplementFieldValue(fieldName string, values []SupplementFieldCandidate) string {
	best := SupplementFieldCandidate{}
	bestScore := -1.0
	caps := providerCapabilities()
	for _, candidate := range values {
		if strings.TrimSpace(candidate.Value) == "" {
			continue
		}
		priority := caps[normalizeSourceName(candidate.Source)].FieldPriority
		score := float64(priority) + candidate.Confidence
		if score > bestScore {
			best = candidate
			bestScore = score
		}
	}
	return best.Value
}
```

- [x] **Step 4: Wire SQL selection**

Replace the existing `ORDER BY confidence DESC, fetched_at DESC` subqueries in `RefreshResolvedMovie` with source priority ordering by adding a `CASE source` expression matching the registry priority order. Keep confidence and fetched_at as tie-breakers.

- [x] **Step 5: Run resolver tests**

Run:

```bash
go test -count=1 -run 'TestSelectSupplementField|TestMovieDetail'
```

Expected: tests pass.

## Task 5: Runtime Smoke Matrix

**Files:**
- Modify: `API.md`
- Modify: `openapi.json`

- [x] **Step 1: Run full Go test suite**

Run:

```bash
go test -count=1 ./...
```

Expected: `ok javinfoapi`.

- [x] **Step 2: Restart JavInfoApi**

Run:

```bash
lsof -nP -iTCP:8080 -sTCP:LISTEN
kill <pid>
go run .
```

Expected: server logs `Server starting on 0.0.0.0:18080`.

- [x] **Step 3: Reapply proxy**

Run:

```bash
curl -sS -X PATCH 'http://localhost:18080/api/v1/config' \
  -H 'Content-Type: application/json' \
  --data '{"proxy_url":"http://127.0.0.1:1082"}'
```

Expected: `{"proxy_url":"http://127.0.0.1:1082","success":true}`.

- [x] **Step 4: Smoke `source=all` on known samples**

Run:

```bash
curl -sS -X POST 'http://localhost:18080/api/v1/supplement/movies/detail/jobs?source=all&source_movie_id=UMD-1010'
curl -sS -X POST 'http://localhost:18080/api/v1/supplement/movies/detail/jobs?source=all&source_movie_id=SIVR-397'
```

Expected: each job reaches `succeeded` when at least one source has a detail, and failed jobs include provider-level diagnostics instead of a generic error.

- [x] **Step 5: Verify JavHub actor output**

Run:

```bash
curl -sS 'http://localhost:5173/api/v1/actresses/1098399/videos?include_supplement=1&page=1&page_size=100' \
  | jq '.data[]? | select((.dvd_id // .content_id // "") | test("UMD|umd"))'
```

Expected: `UMD-1010` contains `runtime_mins`, `release_date`, `jacket_thumb_url`, and `data_origin: "supplement"`.

Verified on 2026-05-10:

- `go test -count=1 ./...` passed.
- JavInfoApi restarted on `0.0.0.0:18080`.
- Proxy config set to `http://127.0.0.1:1082`.
- `source=all&source_movie_id=UMD-1010` succeeded through FANZA; AVBase/MGStage/JavBus failures were isolated in `provider_status`.
- `source=all&source_movie_id=SIVR-397` succeeded through AVBase; FANZA/MGStage/JavBus failures were isolated in `provider_status`.
- JavHub actor API returned `UMD-1010` with `title_ja`, `runtime_mins`, `release_date`, `jacket_thumb_url`, and `data_origin: "supplement"`.

## Task 6: JavBus Provider

**Files:**
- Create: `provider_javbus.go`
- Create: `provider_javbus_test.go`
- Modify: `provider_factory.go`
- Modify: `API.md`
- Modify: `openapi.json`

- [x] **Step 1: Add failing JavBus detail/search fixture tests**

Added coverage for detail field extraction, search candidate extraction, number normalization, cover/sample URL resolution, actors, categories, and `existmag=all` cookie behavior.

- [x] **Step 2: Implement provider and register factory support**

Added `JavBusClient` as both `DetailProvider` and `SearchProvider`; registered direct `source=javbus` and `source=all` participation.

- [x] **Step 3: Reject age verification pages**

Real JavBus currently returns a captcha-backed age verification page through the configured proxy. The provider now returns an explicit error instead of writing empty detail data.

- [x] **Step 4: Verify tests and runtime behavior**

`go test -count=1 ./...` passed. Real `source=javbus&source_movie_id=UMD-1010` returns `javbus age verification page returned`; `source=all` records JavBus as `failed` without blocking successful sources.

## Task 7: Jav321 Provider

**Files:**
- Create: `provider_jav321.go`
- Create: `provider_jav321_test.go`
- Modify: `provider_factory.go`
- Modify: `API.md`
- Modify: `openapi.json`

- [x] **Step 1: Add failing Jav321 detail/search fixture tests**

Added coverage for direct detail parsing and `/search` POST redirect flow. The parser extracts title, number, release date, runtime, maker, series, genres, actors, thumb, cover, and sample images into the unified `MovieDetail` shape.

- [x] **Step 2: Implement provider and register factory support**

Added `Jav321Client` as both `DetailProvider` and `SearchProvider`; registered direct `source=jav321` and `source=all` participation.

- [x] **Step 3: Support DVD display ID fallback**

Direct `source=jav321&source_movie_id=SIVR-397` first tries `/video/sivr397`; when Jav321 returns 404, it falls back to `/search` POST and follows the canonical redirect to `/video/sivr00397`.

- [x] **Step 4: Verify tests and runtime behavior**

Targeted tests passed:

```bash
go test -count=1 -run 'TestJav321|TestProviderCapabilities|TestAllDetailProviderSources|TestNew(Detail|Search)Provider'
```

Full tests passed:

```bash
go test -count=1 ./...
```

Real smoke with proxy passed:

- `source=jav321&source_movie_id=SIVR-397` returned `source_movie_id=sivr00397`, `supplement_movie_id=112`, `resolved_refreshed=1`.
- `source=all&source_movie_id=SIVR-397` returned `avbase` and `jav321` as `succeeded`; FANZA/MGStage/JavBus failures were isolated in `provider_status`.

## Task 8: JavLibrary Provider

**Files:**
- Create: `provider_javlibrary.go`
- Create: `provider_javlibrary_test.go`
- Modify: `provider_factory.go`
- Modify: `API.md`
- Modify: `openapi.json`

- [x] **Step 1: Add failing JavLibrary detail/search fixture tests**

Added coverage for JavLibrary-style detail pages and search result pages. The parser extracts title, number, release date, runtime, maker, label, series, genres, actresses, and cover into the unified `MovieDetail` shape.

- [x] **Step 2: Implement provider and register factory support**

Added `JavLibraryClient` as both `DetailProvider` and `SearchProvider`; registered direct `source=javlibrary` and `source=all` participation.

- [x] **Step 3: Reject Cloudflare challenge pages**

Real JavLibrary currently returns Cloudflare 403 through the configured proxy. The provider detects that page and returns an explicit error instead of writing empty data.

- [x] **Step 4: Verify tests**

Targeted tests passed:

```bash
go test -count=1 -run 'TestJavLibrary|TestProviderCapabilities|TestAllDetailProviderSources|TestNew(Detail|Search)Provider'
```

Full tests passed:

```bash
go test -count=1 ./...
```

Real smoke with proxy:

- Direct `source=javlibrary&source_movie_id=SIVR-397` reached the provider but failed externally due to TLS/Cloudflare blocking.
- `source=all&source_movie_id=SIVR-397` reported `javlibrary=failed` instead of `unavailable`; AVBase and Jav321 still succeeded.

## Task 9: Slow Source Isolation

**Files:**
- Modify: `movie_detail_all_service.go`
- Modify: `movie_detail_all_service_test.go`

- [x] **Step 1: Add failing timeout isolation test**

Added a test with one fast provider and one blocking provider. Expected behavior: `source=all` returns the fast provider result, cancels the slow provider context, and marks the slow provider as `failed`.

- [x] **Step 2: Add per-provider timeout**

`MovieDetailAllService` now wraps each provider task with a per-provider context timeout. Default timeout is 6 seconds; tests can override `service.providerTimeout`.

- [x] **Step 3: Verify tests**

```bash
go test -count=1 -run 'TestMovieDetailAllServiceTimesOutSlowProviderWithoutFailingFastProvider|TestMovieDetailAllService'
go test -count=1 ./...
```

## Task 10: Multi-Source Job Diagnostics

**Files:**
- Modify: `movie_detail_all_service.go`
- Modify: `movie_detail_all_service_test.go`
- Modify: `repository_supplement.go`

- [x] **Step 1: Add result warning helper**

Added `movieDetailResultWarning` to summarize partial provider failures deterministically.

- [x] **Step 2: Persist partial failures on succeeded jobs**

`MarkSupplementMovieDetailJobSucceeded` now writes the partial failure warning to `source_fetch_jobs.last_error` when a `source=all` job succeeds with at least one failed provider. Fully clean successes still store `NULL`.

- [x] **Step 3: Verify tests and runtime behavior**

```bash
go test -count=1 ./...
```

Real job smoke:

- Created `source=all&source_movie_id=SIVR-397` job `133`.
- Job finished `succeeded`, `total_found=2`, `inserted_count=2`, `resolved_refreshed=2`.
- `last_error` contained `partial failures: fanza=...; javbus=...; javlibrary=...; mgstage=...`.

## Self-Review

- Spec coverage: covers source capability roles, reusable provider registration, source diagnostics, one new official-style provider, field priority, and runtime smoke tests.
- Deferred by design: magnet scraping, cache expiry policy, and full UI source-diagnostics presentation should be separate plans after the provider layer stabilizes.
- Placeholder scan: no TBD/TODO placeholders remain; MGStage implementation detail is scoped to specific parser behavior and test fixtures.
- Type consistency: `ProviderCapability`, `ProviderStatus`, `SupplementFieldCandidate`, and provider source constants are introduced before use.
