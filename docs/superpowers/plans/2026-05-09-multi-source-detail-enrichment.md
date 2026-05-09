# Multi-Source Detail Enrichment Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a multi-source detail enrichment pipeline that keeps source scraping separate from unified JavHub-facing resolved video output.

**Architecture:** Providers declare capabilities and emit normalized source records. Repositories persist source detail and field values. A resolver chooses final field values and materializes `resolved_videos` for JavHub.

**Tech Stack:** Go, Gin, pgx/PostgreSQL, existing JavInfoApi supplement schema, Vue/JavHub supplement admin UI.

---

## File Structure

- Modify `normalization.go`: add display DVD formatter.
- Modify `normalization_test.go`: add formatter tests.
- Modify `models_supplement.go`: add `DvdID` to supplement movie summaries and add detail/provider capability types.
- Modify `repository_supplement.go`: write display DVD ID into supplement-only resolved rows and expose `dvd_id` in supplement movie listing.
- Modify `API.md`: document `dvd_id` and detail enrichment direction.
- Create `provider_registry.go`: source descriptors and registry lookup.
- Create `provider_registry_test.go`: registry behavior tests.
- Create `movie_detail_service.go`: detail enrichment service shell.
- Create `movie_detail_service_test.go`: service contract tests.
- Modify JavHub `frontend/src/views/SupplementManagement.vue`: show `movie.dvd_id || movie.canonical_number`.

## Task 1: Foundation DVD Display Fix

**Files:**
- Modify: `normalization.go`
- Modify: `normalization_test.go`
- Modify: `models_supplement.go`
- Modify: `repository_supplement.go`
- Modify in JavHub: `frontend/src/views/SupplementManagement.vue`

- [x] **Step 1: Write failing formatter tests**

Add cases to `normalization_test.go`:

```go
func TestDisplayDVDID(t *testing.T) {
    tests := []struct {
        name string
        raw  string
        want string
    }{
        {name: "canonical letters numbers", raw: "SIVR438", want: "SIVR-438"},
        {name: "already hyphenated", raw: "sivr-438", want: "SIVR-438"},
        {name: "prefix with leading zeros", raw: "SSIS00123", want: "SSIS-00123"},
        {name: "fc2 keeps site style", raw: "FC2PPV1234567", want: "FC2-PPV-1234567"},
        {name: "unknown without digits", raw: "UNKNOWN", want: "UNKNOWN"},
        {name: "empty", raw: "", want: ""},
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            got := displayDVDID(tt.raw)
            if got != tt.want {
                t.Fatalf("displayDVDID(%q) = %q, want %q", tt.raw, got, tt.want)
            }
        })
    }
}
```

- [x] **Step 2: Run red test**

Run: `go test ./... -run TestDisplayDVDID -v`

Expected: FAIL with `undefined: displayDVDID`.

- [x] **Step 3: Implement formatter**

Add `displayDVDID` to `normalization.go`. It should trim, remove source prefixes, uppercase, normalize `_` to `-`, preserve existing hyphenated DVD IDs, format letter+number as `PREFIX-NUMBER`, and handle `FC2PPV1234567` as `FC2-PPV-1234567`.

- [x] **Step 4: Expose `dvd_id` in summary model and query**

Add:

```go
DvdID *string `json:"dvd_id,omitempty"`
```

to `SupplementMovieSummary`, select `displayDVDID(sm.canonical_number)` in `ListSupplementMovies`, and scan it.

- [x] **Step 5: Write display DVD ID to supplement-only resolved rows**

In the supplement-only `INSERT INTO resolved_videos` branch, replace the selected `dvd_id` expression from `sm.canonical_number` to a database-side equivalent:

```sql
CASE
  WHEN sm.canonical_number ~ '^[A-Z]+[0-9].*$'
  THEN regexp_replace(sm.canonical_number, '^([A-Z]+)([0-9].*)$', '\1-\2')
  ELSE sm.canonical_number
END
```

- [x] **Step 6: Update JavHub display fallback**

Change the supplement movie list to:

```vue
<span class="movie-number">{{ movie.dvd_id || movie.canonical_number || '—' }}</span>
<span class="movie-title">{{ movie.title || movie.dvd_id || movie.canonical_number || '—' }}</span>
```

- [x] **Step 7: Verify**

Run:

```bash
go test ./... -run 'TestDisplayDVDID|TestNormalizeMovieNumber|TestAVBaseSourceMovieID' -v
```

Run JavHub relevant frontend tests if available:

```bash
npm test -- SupplementManagement
```

If no focused frontend test exists, run the existing frontend test command from `package.json`.

## Task 2: Provider Capability Registry

**Files:**
- Create: `provider_registry.go`
- Create: `provider_registry_test.go`
- Modify: `models_supplement.go`

- [x] **Step 1: Write registry tests**

Test that AVBase declares filmography and detail capabilities, FANZA declares search/detail, and unknown sources return false.

- [x] **Step 2: Run red test**

Run: `go test ./... -run TestSourceRegistry -v`

Expected: FAIL because registry does not exist.

- [x] **Step 3: Implement descriptors**

Create `SourceDescriptor`, `SourceRegistry`, `DefaultSourceRegistry`, `Get`, and `Supports`.

- [x] **Step 4: Verify**

Run: `go test ./... -run TestSourceRegistry -v`

## Task 3: Movie Detail Contract

**Files:**
- Modify: `models_supplement.go`
- Create: `movie_detail_service.go`
- Create: `movie_detail_service_test.go`

- [x] **Step 1: Define detail tests**

Use a fake `DetailProvider` and fake store. Test that the service fetches by source movie ID, sets source metadata, upserts source detail, upserts field values, and refreshes resolved output.

- [x] **Step 2: Run red test**

Run: `go test ./... -run TestMovieDetailService -v`

Expected: FAIL with undefined detail service/types.

- [x] **Step 3: Implement minimal detail service**

Add `MovieDetail`, `DetailProvider`, `MovieDetailStore`, and `MovieDetailService.EnrichMovie`.

- [x] **Step 4: Verify**

Run: `go test ./... -run TestMovieDetailService -v`

## Task 4: Repository Detail Persistence

**Files:**
- Modify: `repository_supplement.go`
- Add focused repository tests if a database test harness exists.

- [x] **Step 1: Add repository interface methods**

Add:

```go
UpsertSourceMovieDetail(ctx context.Context, detail MovieDetail) error
UpsertSupplementMovieFieldValues(ctx context.Context, supplementMovieID int64, detail MovieDetail) error
FindSupplementMovieForDetail(ctx context.Context, detail MovieDetail) (int64, error)
```

- [x] **Step 2: Persist detail rows**

Use `source_movie_details` with `ON CONFLICT (source, source_movie_id) DO UPDATE`.

- [x] **Step 3: Persist field values**

Write non-empty detail fields into `supplement_movie_field_values`.

- [x] **Step 4: Verify**

Run: `go test ./... -run 'TestMovieDetailService|TestSupplement' -v`

## Task 5: Resolver Policy

**Files:**
- Create: `field_resolver.go`
- Create: `field_resolver_test.go`
- Modify: `repository_supplement.go`

- [x] **Step 1: Write resolver tests**

Test priority ordering, confidence fallback, fetched-at fallback, and existing-value stability.

- [x] **Step 2: Run red test**

Run: `go test ./... -run TestFieldResolver -v`

- [x] **Step 3: Implement resolver**

Implement field candidate selection using source priority, confidence, fetched time, and stable existing value.

- [x] **Step 4: Wire resolver into resolved refresh**

Start with fields already present in `resolved_videos`: title, release date, runtime, cover, sample URL.

- [x] **Step 5: Verify**

Run: `go test ./... -run 'TestFieldResolver|TestMovieDetailService|TestSupplement' -v`

## Task 6: First Detail Provider

**Files:**
- Modify or create provider file based on selected source.
- Add provider tests with `httptest.Server`.

- [x] **Step 1: Choose first detail source**

Recommended order: FANZA/DMM if reachable and stable, otherwise AVBase detail because AVBase filmography is already integrated.

- [x] **Step 2: Write provider detail tests**

Use saved representative HTML or JSON fixtures. Assert normalized `MovieDetail` fields.

- [x] **Step 3: Implement provider**

Keep provider DTOs private. Only emit `MovieDetail`.

- [x] **Step 4: Verify**

Run provider tests and full Go tests.

## Task 7: Admin and Batch Workflow

**Files:**
- Modify: `handler_supplement.go`
- Modify: `repository_supplement.go`
- Modify JavHub supplement admin view.

- [x] **Step 1: Add detail job endpoints**

Add endpoints for enqueueing single and batch detail jobs.

- [x] **Step 2: Add quality filters**

Expose filters for missing cover, missing runtime, missing maker, missing categories, and low completeness.

- [x] **Step 3: Add JavHub controls**

Add admin actions for rerun detail, refresh resolved, and source diagnostics.

- [x] **Step 4: Verify**

Run Go tests, JavHub backend tests, and frontend tests.

## Self-Review

- Spec coverage: the plan covers identity formatting, provider capabilities, detail contract, source persistence, field resolution, first detail provider, and JavHub admin evolution.
- Placeholder scan: no `TBD` or open-ended implementation steps remain; source choice in Task 6 is intentionally a decision point after reachability checks.
- Type consistency: `SourceDescriptor`, `MovieDetail`, `DetailProvider`, `MovieDetailStore`, and resolver terms are introduced before use.
