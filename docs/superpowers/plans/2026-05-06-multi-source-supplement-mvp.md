# Multi-Source Supplement MVP Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the first MVP of the multi-source supplement pipeline: AVBase actor filmography ingestion, conservative identity resolution, resolved materialized actor-video rows, and an opt-in resolved actor videos API.

**Architecture:** r18.dev derived tables remain read-only. AVBase filmography items enter source tables, are resolved into supplement canonical tables, then refreshed into `resolved_videos` and `resolved_video_actresses` for stable API pagination. The first API keeps current behavior by default and uses resolved rows only when `include_supplement=1`.

**Tech Stack:** Go 1.23, Gin, pgx v5, PostgreSQL, standard-library `net/http` for AVBase MVP client, Go `testing` package.

---

## File Structure

Create or modify these files:

- Create: `docs/sql/001_multi_source_supplement.sql` — source, supplement, and resolved table schema.
- Create: `normalization.go` — catalog number normalization helpers.
- Create: `normalization_test.go` — unit tests for number normalization.
- Create: `models_supplement.go` — supplement pipeline request/result structs and service interfaces.
- Create: `filmography_service.go` — orchestrates actress lookup, provider fetch, source upsert, identity resolution, resolved refresh.
- Create: `filmography_service_test.go` — unit tests with fake provider/store.
- Create: `provider_avbase.go` — AVBase Next.js data client implementing `FilmographyProvider`.
- Create: `provider_avbase_test.go` — `httptest` coverage for build ID parsing and paginated filmography conversion.
- Create: `repository_supplement.go` — pgx-backed source upsert, identity resolver, resolved refresh, and resolved actor-video query.
- Create: `handler_supplement.go` — `POST /api/v1/supplement/actresses/:id/filmography` handler.
- Modify: `models.go` — add resolved/provenance fields to `Video`.
- Modify: `handler_actress.go` — route `include_supplement=1` actor videos to resolved query.
- Modify: `main.go` — register supplement ingestion route.
- Modify: `API.md` — document new schema, ingestion endpoint, and `include_supplement` behavior.

---

### Task 1: Add supplement/resolved schema SQL

**Files:**
- Create: `docs/sql/001_multi_source_supplement.sql`

- [ ] **Step 1: Create the SQL directory**

Run:

```bash
mkdir -p docs/sql
```

Expected: command exits successfully.

- [ ] **Step 2: Write the schema file**

Create `docs/sql/001_multi_source_supplement.sql` with this content:

```sql
-- Multi-source supplement MVP schema.
-- r18.dev derived_* tables remain read-only inputs.

CREATE TABLE IF NOT EXISTS source_fetch_jobs (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL,
    job_type TEXT NOT NULL,
    local_actress_id INTEGER,
    source_actor_id TEXT,
    source_actor_name TEXT,
    status TEXT NOT NULL DEFAULT 'pending',
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    last_error TEXT,
    total_found INTEGER NOT NULL DEFAULT 0,
    inserted_count INTEGER NOT NULL DEFAULT 0,
    updated_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_source_fetch_jobs_actor
    ON source_fetch_jobs(source, job_type, local_actress_id, created_at DESC);

CREATE TABLE IF NOT EXISTS source_filmography_items (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL,
    local_actress_id INTEGER,
    source_actor_id TEXT,
    source_actor_name TEXT,
    source_movie_id TEXT NOT NULL,
    source_url TEXT,
    raw_number TEXT,
    normalized_number TEXT,
    title TEXT,
    release_date DATE,
    actor_names TEXT[] NOT NULL DEFAULT '{}',
    raw_data JSONB,
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source, source_actor_id, source_movie_id)
);

CREATE INDEX IF NOT EXISTS idx_source_filmography_local_actress
    ON source_filmography_items(local_actress_id);

CREATE INDEX IF NOT EXISTS idx_source_filmography_normalized_number
    ON source_filmography_items(normalized_number);

CREATE TABLE IF NOT EXISTS source_movie_details (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL,
    source_movie_id TEXT NOT NULL,
    source_url TEXT,
    raw_number TEXT,
    normalized_number TEXT,
    title TEXT,
    release_date DATE,
    runtime_mins INTEGER,
    cover_url TEXT,
    maker_name TEXT,
    label_name TEXT,
    series_name TEXT,
    genres TEXT[] NOT NULL DEFAULT '{}',
    actor_names TEXT[] NOT NULL DEFAULT '{}',
    sample_image_urls TEXT[] NOT NULL DEFAULT '{}',
    raw_data JSONB,
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source, source_movie_id)
);

CREATE INDEX IF NOT EXISTS idx_source_movie_details_normalized_number
    ON source_movie_details(normalized_number);

CREATE TABLE IF NOT EXISTS supplement_movies (
    id BIGSERIAL PRIMARY KEY,
    canonical_number TEXT,
    title TEXT,
    release_date DATE,
    cover_url TEXT,
    matched_content_id TEXT,
    status TEXT NOT NULL DEFAULT 'candidate',
    confidence NUMERIC(4, 3) NOT NULL DEFAULT 0.500,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_supplement_movies_canonical_number
    ON supplement_movies(canonical_number)
    WHERE canonical_number IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_supplement_movies_matched_content_id
    ON supplement_movies(matched_content_id);

CREATE TABLE IF NOT EXISTS supplement_movie_identities (
    id BIGSERIAL PRIMARY KEY,
    supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
    source TEXT NOT NULL,
    source_movie_id TEXT NOT NULL,
    source_product_id TEXT,
    source_url TEXT,
    raw_number TEXT,
    normalized_number TEXT,
    confidence NUMERIC(4, 3) NOT NULL DEFAULT 0.500,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source, source_movie_id)
);

CREATE INDEX IF NOT EXISTS idx_supplement_identities_number
    ON supplement_movie_identities(normalized_number);

CREATE TABLE IF NOT EXISTS supplement_movie_actresses (
    id BIGSERIAL PRIMARY KEY,
    supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
    local_actress_id INTEGER,
    source TEXT NOT NULL,
    source_actor_id TEXT,
    actress_name TEXT NOT NULL,
    ordinality INTEGER,
    actor_identity_key TEXT GENERATED ALWAYS AS (COALESCE(source_actor_id, actress_name)) STORED,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (supplement_movie_id, source, actor_identity_key)
);

CREATE INDEX IF NOT EXISTS idx_supplement_actresses_local_actress
    ON supplement_movie_actresses(local_actress_id);

CREATE TABLE IF NOT EXISTS supplement_movie_field_values (
    id BIGSERIAL PRIMARY KEY,
    supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
    field_name TEXT NOT NULL,
    field_value TEXT NOT NULL,
    source TEXT NOT NULL,
    confidence NUMERIC(4, 3) NOT NULL DEFAULT 0.500,
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (supplement_movie_id, field_name, source)
);

CREATE INDEX IF NOT EXISTS idx_supplement_field_values_movie_field
    ON supplement_movie_field_values(supplement_movie_id, field_name);

CREATE TABLE IF NOT EXISTS resolved_videos (
    resolved_id TEXT PRIMARY KEY,
    primary_content_id TEXT,
    supplement_movie_id BIGINT,
    canonical_number TEXT,
    dvd_id TEXT,
    title_en TEXT,
    title_ja TEXT,
    runtime_mins INTEGER,
    release_date DATE,
    jacket_thumb_url TEXT,
    jacket_full_url TEXT,
    sample_url TEXT,
    maker_name TEXT,
    label_name TEXT,
    series_name TEXT,
    service_code TEXT,
    data_origin TEXT NOT NULL,
    completeness_score INTEGER NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_resolved_videos_content_id
    ON resolved_videos(primary_content_id);

CREATE INDEX IF NOT EXISTS idx_resolved_videos_supplement_movie
    ON resolved_videos(supplement_movie_id);

CREATE INDEX IF NOT EXISTS idx_resolved_videos_release_date
    ON resolved_videos(release_date DESC NULLS LAST, resolved_id DESC);

CREATE INDEX IF NOT EXISTS idx_resolved_videos_canonical_number
    ON resolved_videos(canonical_number);

CREATE TABLE IF NOT EXISTS resolved_video_actresses (
    resolved_id TEXT NOT NULL REFERENCES resolved_videos(resolved_id) ON DELETE CASCADE,
    local_actress_id INTEGER,
    actress_name TEXT NOT NULL,
    ordinality INTEGER,
    source TEXT NOT NULL,
    PRIMARY KEY (resolved_id, source, actress_name)
);

CREATE INDEX IF NOT EXISTS idx_resolved_video_actresses_local_actress
    ON resolved_video_actresses(local_actress_id, resolved_id);
```

- [ ] **Step 3: Validate the SQL against the development database**

Run:

```bash
psql "postgres://${DB_USER:-kongmei}:${DB_PASSWORD:-}@${DB_HOST:-localhost}:${DB_PORT:-5432}/${DB_NAME:-r18}" -v ON_ERROR_STOP=1 -f docs/sql/001_multi_source_supplement.sql
```

Expected: `CREATE TABLE` / `CREATE INDEX` notices or `already exists` notices, exit code 0.

- [ ] **Step 4: Commit**

```bash
git add docs/sql/001_multi_source_supplement.sql
git commit -m "feat: add multi-source supplement schema"
```

---

### Task 2: Add number normalization helpers

**Files:**
- Create: `normalization.go`
- Create: `normalization_test.go`

- [ ] **Step 1: Write failing normalization tests**

Create `normalization_test.go`:

```go
package main

import "testing"

func TestNormalizeMovieNumber(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "hyphenated", raw: "ABP-588", want: "ABP588"},
		{name: "lowercase", raw: "abp588", want: "ABP588"},
		{name: "avbase prefix", raw: "prestige:ABP-588", want: "ABP588"},
		{name: "underscore", raw: "SSIS_00123", want: "SSIS00123"},
		{name: "spaces", raw: "  midv 001  ", want: "MIDV001"},
		{name: "empty", raw: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeMovieNumber(tt.raw)
			if got != tt.want {
				t.Fatalf("normalizeMovieNumber(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestAVBaseSourceMovieID(t *testing.T) {
	sourceMovieID, rawNumber, normalized := avbaseMovieIdentity("prestige", "ABP-588")
	if sourceMovieID != "prestige:ABP-588" {
		t.Fatalf("sourceMovieID = %q", sourceMovieID)
	}
	if rawNumber != "ABP-588" {
		t.Fatalf("rawNumber = %q", rawNumber)
	}
	if normalized != "ABP588" {
		t.Fatalf("normalized = %q", normalized)
	}

	sourceMovieID, rawNumber, normalized = avbaseMovieIdentity("", "SSIS-123")
	if sourceMovieID != "SSIS-123" || rawNumber != "SSIS-123" || normalized != "SSIS123" {
		t.Fatalf("identity without prefix = (%q, %q, %q)", sourceMovieID, rawNumber, normalized)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run:

```bash
go test ./... -run 'TestNormalizeMovieNumber|TestAVBaseSourceMovieID' -v
```

Expected: FAIL with `undefined: normalizeMovieNumber` and `undefined: avbaseMovieIdentity`.

- [ ] **Step 3: Implement normalization helpers**

Create `normalization.go`:

```go
package main

import (
	"strings"
	"unicode"
)

func normalizeMovieNumber(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if idx := strings.LastIndex(raw, ":"); idx >= 0 && idx+1 < len(raw) {
		raw = raw[idx+1:]
	}

	var b strings.Builder
	for _, r := range raw {
		if unicode.IsSpace(r) || r == '-' || r == '_' {
			continue
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String()
}

func avbaseMovieIdentity(prefix, workID string) (sourceMovieID string, rawNumber string, normalizedNumber string) {
	rawNumber = strings.TrimSpace(workID)
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		sourceMovieID = rawNumber
	} else {
		sourceMovieID = prefix + ":" + rawNumber
	}
	return sourceMovieID, rawNumber, normalizeMovieNumber(rawNumber)
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run:

```bash
go test ./... -run 'TestNormalizeMovieNumber|TestAVBaseSourceMovieID' -v
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add normalization.go normalization_test.go
git commit -m "feat: normalize supplement movie numbers"
```

---

### Task 3: Add supplement models and service orchestration

**Files:**
- Create: `models_supplement.go`
- Create: `filmography_service.go`
- Create: `filmography_service_test.go`

- [ ] **Step 1: Write failing service tests**

Create `filmography_service_test.go`:

```go
package main

import (
	"context"
	"errors"
	"testing"
)

type fakeFilmographyProvider struct {
	source string
	items  []FilmographyItem
	err    error
	name   string
}

func (p *fakeFilmographyProvider) Source() string { return p.source }

func (p *fakeFilmographyProvider) GetAllTalentFilmography(ctx context.Context, name string) ([]FilmographyItem, error) {
	p.name = name
	return p.items, p.err
}

type fakeFilmographyStore struct {
	actress       Actress
	actressErr    error
	inserted      []bool
	outcomes      []ResolveOutcome
	refreshCount  int
	refreshErr    error
	storedItems   []FilmographyItem
	resolvedItems []FilmographyItem
}

func (s *fakeFilmographyStore) GetActress(ctx context.Context, id int) (Actress, error) {
	return s.actress, s.actressErr
}

func (s *fakeFilmographyStore) UpsertSourceFilmographyItem(ctx context.Context, item FilmographyItem) (bool, error) {
	s.storedItems = append(s.storedItems, item)
	if len(s.inserted) == 0 {
		return true, nil
	}
	inserted := s.inserted[0]
	s.inserted = s.inserted[1:]
	return inserted, nil
}

func (s *fakeFilmographyStore) ResolveFilmographyItem(ctx context.Context, item FilmographyItem) (ResolveOutcome, error) {
	s.resolvedItems = append(s.resolvedItems, item)
	if len(s.outcomes) == 0 {
		return ResolveOutcome{CreatedSupplement: true}, nil
	}
	outcome := s.outcomes[0]
	s.outcomes = s.outcomes[1:]
	return outcome, nil
}

func (s *fakeFilmographyStore) RefreshResolvedActress(ctx context.Context, actressID int) (int, error) {
	return s.refreshCount, s.refreshErr
}

func strPtr(v string) *string { return &v }

func TestSupplementActressFilmographyUsesBestJapaneseName(t *testing.T) {
	provider := &fakeFilmographyProvider{
		source: "avbase",
		items: []FilmographyItem{{
			Source:           "avbase",
			SourceMovieID:    "prestige:ABP-588",
			RawNumber:        "ABP-588",
			NormalizedNumber: "ABP588",
			Title:            "sample",
		}},
	}
	store := &fakeFilmographyStore{
		actress: Actress{ID: 10, NameRomaji: strPtr("Ruka Itoi"), NameKanji: strPtr("糸井瑠花")},
		inserted: []bool{true},
		outcomes: []ResolveOutcome{{CreatedSupplement: true}},
		refreshCount: 1,
	}
	service := NewFilmographyService(provider, store)

	got, err := service.SupplementActressFilmography(context.Background(), 10)
	if err != nil {
		t.Fatalf("SupplementActressFilmography returned error: %v", err)
	}
	if provider.name != "糸井瑠花" {
		t.Fatalf("provider name = %q", provider.name)
	}
	if got.TotalFound != 1 || got.SourceInserted != 1 || got.SupplementCreated != 1 || got.MatchedR18 != 0 || got.ResolvedRefreshed != 1 {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestSupplementActressFilmographyCountsInsertedUpdatedMatched(t *testing.T) {
	provider := &fakeFilmographyProvider{
		source: "avbase",
		items: []FilmographyItem{
			{Source: "avbase", SourceMovieID: "a:AAA-001", RawNumber: "AAA-001", NormalizedNumber: "AAA001"},
			{Source: "avbase", SourceMovieID: "b:BBB-002", RawNumber: "BBB-002", NormalizedNumber: "BBB002"},
		},
	}
	store := &fakeFilmographyStore{
		actress: Actress{ID: 11, NameKana: strPtr("かな名")},
		inserted: []bool{true, false},
		outcomes: []ResolveOutcome{{MatchedContentID: "aaa001"}, {CreatedSupplement: true}},
		refreshCount: 2,
	}
	service := NewFilmographyService(provider, store)

	got, err := service.SupplementActressFilmography(context.Background(), 11)
	if err != nil {
		t.Fatalf("SupplementActressFilmography returned error: %v", err)
	}
	if provider.name != "かな名" {
		t.Fatalf("provider name = %q", provider.name)
	}
	if got.TotalFound != 2 || got.SourceInserted != 1 || got.SourceUpdated != 1 || got.MatchedR18 != 1 || got.SupplementCreated != 1 || got.ResolvedRefreshed != 2 {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestSupplementActressFilmographyRequiresUsableName(t *testing.T) {
	provider := &fakeFilmographyProvider{source: "avbase"}
	store := &fakeFilmographyStore{actress: Actress{ID: 12}}
	service := NewFilmographyService(provider, store)

	_, err := service.SupplementActressFilmography(context.Background(), 12)
	if !errors.Is(err, ErrActressNameMissing) {
		t.Fatalf("error = %v, want ErrActressNameMissing", err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run:

```bash
go test ./... -run 'TestSupplementActressFilmography' -v
```

Expected: FAIL with undefined supplement service types.

- [ ] **Step 3: Add supplement models and interfaces**

Create `models_supplement.go`:

```go
package main

import (
	"context"
	"encoding/json"
	"time"
)

type FilmographyItem struct {
	Source           string
	SourceActorID    string
	SourceActorName  string
	LocalActressID   int
	SourceMovieID    string
	SourceURL        string
	RawNumber        string
	NormalizedNumber string
	Title            string
	ReleaseDate      *time.Time
	ActorNames       []string
	RawData          json.RawMessage
}

type ResolveOutcome struct {
	SupplementMovieID int64
	CreatedSupplement bool
	MatchedContentID  string
}

type SupplementFilmographyResult struct {
	ActressID          int    `json:"actress_id"`
	ActressName        string `json:"actress_name"`
	Source             string `json:"source"`
	TotalFound         int    `json:"total_found"`
	SourceInserted     int    `json:"source_inserted"`
	SourceUpdated      int    `json:"source_updated"`
	SupplementCreated  int    `json:"supplement_created"`
	MatchedR18         int    `json:"matched_r18"`
	ResolvedRefreshed  int    `json:"resolved_refreshed"`
}

type FilmographyProvider interface {
	Source() string
	GetAllTalentFilmography(ctx context.Context, name string) ([]FilmographyItem, error)
}

type FilmographyStore interface {
	GetActress(ctx context.Context, id int) (Actress, error)
	UpsertSourceFilmographyItem(ctx context.Context, item FilmographyItem) (bool, error)
	ResolveFilmographyItem(ctx context.Context, item FilmographyItem) (ResolveOutcome, error)
	RefreshResolvedActress(ctx context.Context, actressID int) (int, error)
}

type ResolvedActressVideoQuery struct {
	ActressID   int
	Page        int
	PageSize    int
	ServiceCode string
	Year        int
	SortBy      string
}
```

- [ ] **Step 4: Add service implementation**

Create `filmography_service.go`:

```go
package main

import (
	"context"
	"errors"
	"strings"
)

var ErrActressNameMissing = errors.New("actress has no usable name")

type FilmographyService struct {
	provider FilmographyProvider
	store    FilmographyStore
}

func NewFilmographyService(provider FilmographyProvider, store FilmographyStore) *FilmographyService {
	return &FilmographyService{provider: provider, store: store}
}

func (s *FilmographyService) SupplementActressFilmography(ctx context.Context, actressID int) (*SupplementFilmographyResult, error) {
	actress, err := s.store.GetActress(ctx, actressID)
	if err != nil {
		return nil, err
	}

	actressName := bestActressLookupName(actress)
	if actressName == "" {
		return nil, ErrActressNameMissing
	}

	items, err := s.provider.GetAllTalentFilmography(ctx, actressName)
	if err != nil {
		return nil, err
	}

	result := &SupplementFilmographyResult{
		ActressID:   actressID,
		ActressName: actressName,
		Source:      s.provider.Source(),
		TotalFound:  len(items),
	}

	for _, item := range items {
		item.Source = s.provider.Source()
		item.LocalActressID = actressID
		if item.SourceActorName == "" {
			item.SourceActorName = actressName
		}

		inserted, err := s.store.UpsertSourceFilmographyItem(ctx, item)
		if err != nil {
			return nil, err
		}
		if inserted {
			result.SourceInserted++
		} else {
			result.SourceUpdated++
		}

		outcome, err := s.store.ResolveFilmographyItem(ctx, item)
		if err != nil {
			return nil, err
		}
		if outcome.CreatedSupplement {
			result.SupplementCreated++
		}
		if outcome.MatchedContentID != "" {
			result.MatchedR18++
		}
	}

	refreshed, err := s.store.RefreshResolvedActress(ctx, actressID)
	if err != nil {
		return nil, err
	}
	result.ResolvedRefreshed = refreshed

	return result, nil
}

func bestActressLookupName(a Actress) string {
	for _, candidate := range []*string{a.NameKanji, a.NameKana, a.NameRomaji} {
		if candidate == nil {
			continue
		}
		name := strings.TrimSpace(*candidate)
		if name != "" {
			return name
		}
	}
	return ""
}
```

- [ ] **Step 5: Run service tests**

Run:

```bash
go test ./... -run 'TestSupplementActressFilmography' -v
```

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add models_supplement.go filmography_service.go filmography_service_test.go
git commit -m "feat: add filmography supplement service"
```

---

### Task 4: Add AVBase filmography provider

**Files:**
- Create: `provider_avbase.go`
- Create: `provider_avbase_test.go`

- [ ] **Step 1: Write failing AVBase provider tests**

Create `provider_avbase_test.go`:

```go
package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAVBaseGetAllTalentFilmography(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><body><script id="__NEXT_DATA__" type="application/json">{"buildId":"build123"}</script></body></html>`))
		case strings.HasPrefix(r.URL.Path, "/_next/data/build123/talents/") && r.URL.Query().Get("page") == "2":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"pageProps":{"talent":{"id":67596,"name":"糸井瑠花"},"works":[{"id":2,"prefix":"s1","work_id":"SSIS-123","title":"second","min_date":"2024-02-03","actors":[{"name":"糸井瑠花"}]}],"total":31,"page":2}}`))
		case strings.HasPrefix(r.URL.Path, "/_next/data/build123/talents/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"pageProps":{"talent":{"id":67596,"name":"糸井瑠花"},"works":[{"id":1,"prefix":"prestige","work_id":"ABP-588","title":"first","min_date":"2024-01-02","actors":[{"name":"糸井瑠花"},{"name":"共演者"}]}],"total":31,"page":1}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewAVBaseClientWithBaseURL(server.URL + "/")
	items, err := client.GetAllTalentFilmography(context.Background(), "糸井瑠花")
	if err != nil {
		t.Fatalf("GetAllTalentFilmography returned error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if items[0].Source != "avbase" || items[0].SourceActorID != "67596" || items[0].SourceActorName != "糸井瑠花" {
		t.Fatalf("unexpected actor/source fields: %+v", items[0])
	}
	if items[0].SourceMovieID != "prestige:ABP-588" || items[0].RawNumber != "ABP-588" || items[0].NormalizedNumber != "ABP588" {
		t.Fatalf("unexpected identity fields: %+v", items[0])
	}
	if items[0].Title != "first" || items[0].ReleaseDate == nil || items[0].ReleaseDate.Format("2006-01-02") != "2024-01-02" {
		t.Fatalf("unexpected metadata fields: %+v", items[0])
	}
	if len(items[0].ActorNames) != 2 || items[0].ActorNames[1] != "共演者" {
		t.Fatalf("unexpected actors: %+v", items[0].ActorNames)
	}
	if items[1].SourceMovieID != "s1:SSIS-123" || items[1].NormalizedNumber != "SSIS123" {
		t.Fatalf("unexpected second item: %+v", items[1])
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run:

```bash
go test ./... -run TestAVBaseGetAllTalentFilmography -v
```

Expected: FAIL with `undefined: NewAVBaseClientWithBaseURL`.

- [ ] **Step 3: Implement AVBase provider**

Create `provider_avbase.go`:

```go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const avbaseSourceName = "avbase"

var nextDataScriptRE = regexp.MustCompile(`(?s)<script[^>]+id=["']__NEXT_DATA__["'][^>]*>(.*?)</script>`)

type AVBaseClient struct {
	baseURL       string
	httpClient    *http.Client
	mu            sync.Mutex
	cachedBuildID string
	buildIDUntil  time.Time
}

func NewAVBaseClient() *AVBaseClient {
	return NewAVBaseClientWithBaseURL("https://www.avbase.net/")
}

func NewAVBaseClientWithBaseURL(baseURL string) *AVBaseClient {
	if !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}
	return &AVBaseClient{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (c *AVBaseClient) Source() string { return avbaseSourceName }

func (c *AVBaseClient) GetAllTalentFilmography(ctx context.Context, name string) ([]FilmographyItem, error) {
	first, err := c.getTalentFilmographyPage(ctx, name, 1)
	if err != nil {
		return nil, err
	}
	items := c.convertTalentResponse(first)
	totalPages := (first.PageProps.Total + 29) / 30
	for page := 2; page <= totalPages; page++ {
		resp, err := c.getTalentFilmographyPage(ctx, name, page)
		if err != nil {
			return nil, err
		}
		items = append(items, c.convertTalentResponse(resp)...)
	}
	return items, nil
}

func (c *AVBaseClient) getBuildID(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.cachedBuildID != "" && time.Now().Before(c.buildIDUntil) {
		buildID := c.cachedBuildID
		c.mu.Unlock()
		return buildID, nil
	}
	c.mu.Unlock()

	body, err := c.get(ctx, c.baseURL)
	if err != nil {
		return "", err
	}
	matches := nextDataScriptRE.FindSubmatch(body)
	if len(matches) < 2 {
		return "", fmt.Errorf("avbase build id not found")
	}
	var data struct {
		BuildID string `json:"buildId"`
	}
	if err := json.Unmarshal([]byte(html.UnescapeString(string(matches[1]))), &data); err != nil {
		return "", err
	}
	if data.BuildID == "" {
		return "", fmt.Errorf("avbase build id is empty")
	}

	c.mu.Lock()
	c.cachedBuildID = data.BuildID
	c.buildIDUntil = time.Now().Add(2 * time.Hour)
	c.mu.Unlock()
	return data.BuildID, nil
}

func (c *AVBaseClient) getTalentFilmographyPage(ctx context.Context, name string, page int) (*avbaseTalentResponse, error) {
	buildID, err := c.getBuildID(ctx)
	if err != nil {
		return nil, err
	}
	apiURL := c.baseURL + "_next/data/" + url.PathEscape(buildID) + "/talents/" + url.PathEscape(name) + ".json"
	if page > 1 {
		apiURL += "?page=" + strconv.Itoa(page)
	}

	body, err := c.get(ctx, apiURL)
	if err != nil {
		return nil, err
	}
	var resp avbaseTalentResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *AVBaseClient) get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X) AppleWebKit/537.36 Chrome/124 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/json")
	req.Header.Set("Referer", c.baseURL)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("avbase request failed: %s", resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func (c *AVBaseClient) convertTalentResponse(resp *avbaseTalentResponse) []FilmographyItem {
	items := make([]FilmographyItem, 0, len(resp.PageProps.Works))
	talentID := ""
	if resp.PageProps.Talent.ID != 0 {
		talentID = strconv.Itoa(resp.PageProps.Talent.ID)
	}
	for _, work := range resp.PageProps.Works {
		sourceMovieID, rawNumber, normalizedNumber := avbaseMovieIdentity(work.Prefix, work.WorkID)
		actorNames := make([]string, 0, len(work.Actors))
		for _, actor := range work.Actors {
			if strings.TrimSpace(actor.Name) != "" {
				actorNames = append(actorNames, actor.Name)
			}
		}
		var releaseDate *time.Time
		if parsed, err := time.Parse("2006-01-02", work.MinDate); err == nil {
			releaseDate = &parsed
		}
		raw, _ := json.Marshal(work)
		items = append(items, FilmographyItem{
			Source:           avbaseSourceName,
			SourceActorID:    talentID,
			SourceActorName:  resp.PageProps.Talent.Name,
			SourceMovieID:    sourceMovieID,
			SourceURL:        c.baseURL + "works/" + url.PathEscape(sourceMovieID),
			RawNumber:        rawNumber,
			NormalizedNumber: normalizedNumber,
			Title:            work.Title,
			ReleaseDate:      releaseDate,
			ActorNames:       actorNames,
			RawData:          raw,
		})
	}
	return items
}

type avbaseTalentResponse struct {
	PageProps struct {
		Talent struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"talent"`
		Works []avbaseWorkResponse `json:"works"`
		Total int                  `json:"total"`
		Page  int                  `json:"page"`
	} `json:"pageProps"`
}

type avbaseWorkResponse struct {
	ID      int    `json:"id"`
	Prefix  string `json:"prefix"`
	WorkID  string `json:"work_id"`
	Title   string `json:"title"`
	MinDate string `json:"min_date"`
	Actors  []struct {
		Name string `json:"name"`
	} `json:"actors"`
}
```

- [ ] **Step 4: Run AVBase provider test**

Run:

```bash
go test ./... -run TestAVBaseGetAllTalentFilmography -v
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add provider_avbase.go provider_avbase_test.go
git commit -m "feat: add avbase filmography provider"
```

---

### Task 5: Add pgx supplement repository

**Files:**
- Create: `repository_supplement.go`

- [ ] **Step 1: Write repository implementation**

Create `repository_supplement.go`:

```go
package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type supplementRepository struct {
	pool *pgxpool.Pool
}

func newSupplementRepository(pool *pgxpool.Pool) *supplementRepository {
	return &supplementRepository{pool: pool}
}

func (r *supplementRepository) GetActress(ctx context.Context, id int) (Actress, error) {
	var a Actress
	err := r.pool.QueryRow(ctx, `
		SELECT id, name_romaji, name_kanji, name_kana, image_url
		FROM derived_actress
		WHERE id = $1
	`, id).Scan(&a.ID, &a.NameRomaji, &a.NameKanji, &a.NameKana, &a.ImageURL)
	return a, err
}

func (r *supplementRepository) UpsertSourceFilmographyItem(ctx context.Context, item FilmographyItem) (bool, error) {
	var inserted bool
	err := r.pool.QueryRow(ctx, `
		INSERT INTO source_filmography_items (
			source, local_actress_id, source_actor_id, source_actor_name,
			source_movie_id, source_url, raw_number, normalized_number,
			title, release_date, actor_names, raw_data, fetched_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,NOW())
		ON CONFLICT (source, source_actor_id, source_movie_id) DO UPDATE SET
			local_actress_id = EXCLUDED.local_actress_id,
			source_actor_name = EXCLUDED.source_actor_name,
			source_url = EXCLUDED.source_url,
			raw_number = EXCLUDED.raw_number,
			normalized_number = EXCLUDED.normalized_number,
			title = EXCLUDED.title,
			release_date = EXCLUDED.release_date,
			actor_names = EXCLUDED.actor_names,
			raw_data = EXCLUDED.raw_data,
			fetched_at = NOW()
		RETURNING xmax = 0
	`, item.Source, item.LocalActressID, item.SourceActorID, item.SourceActorName,
		item.SourceMovieID, item.SourceURL, item.RawNumber, item.NormalizedNumber,
		item.Title, item.ReleaseDate, item.ActorNames, item.RawData).Scan(&inserted)
	return inserted, err
}

func (r *supplementRepository) ResolveFilmographyItem(ctx context.Context, item FilmographyItem) (ResolveOutcome, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ResolveOutcome{}, err
	}
	defer tx.Rollback(ctx)

	matchedContentID, err := findR18ContentID(ctx, tx, item.NormalizedNumber)
	if err != nil {
		return ResolveOutcome{}, err
	}

	var supplementID int64
	created := false
	status := "candidate"
	confidence := 0.700
	if matchedContentID != "" {
		status = "matched_r18"
		confidence = 0.950
	}

	if item.NormalizedNumber != "" {
		err = tx.QueryRow(ctx, `
			INSERT INTO supplement_movies (canonical_number, title, release_date, cover_url, matched_content_id, status, confidence, updated_at)
			VALUES ($1,$2,$3,NULL,$4,$5,$6,NOW())
			ON CONFLICT (canonical_number) WHERE canonical_number IS NOT NULL DO UPDATE SET
				title = COALESCE(supplement_movies.title, EXCLUDED.title),
				release_date = COALESCE(supplement_movies.release_date, EXCLUDED.release_date),
				matched_content_id = COALESCE(supplement_movies.matched_content_id, EXCLUDED.matched_content_id),
				status = CASE WHEN EXCLUDED.matched_content_id IS NOT NULL THEN 'matched_r18' ELSE supplement_movies.status END,
				confidence = GREATEST(supplement_movies.confidence, EXCLUDED.confidence),
				updated_at = NOW()
			RETURNING id, xmax = 0
		`, item.NormalizedNumber, nullEmpty(item.Title), item.ReleaseDate, nullEmpty(matchedContentID), status, confidence).Scan(&supplementID, &created)
	} else {
		err = tx.QueryRow(ctx, `
			INSERT INTO supplement_movies (canonical_number, title, release_date, matched_content_id, status, confidence, updated_at)
			VALUES (NULL,$1,$2,$3,$4,$5,NOW())
			RETURNING id, true
		`, nullEmpty(item.Title), item.ReleaseDate, nullEmpty(matchedContentID), status, confidence).Scan(&supplementID, &created)
	}
	if err != nil {
		return ResolveOutcome{}, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO supplement_movie_identities (
			supplement_movie_id, source, source_movie_id, source_url,
			raw_number, normalized_number, confidence
		) VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (source, source_movie_id) DO UPDATE SET
			supplement_movie_id = EXCLUDED.supplement_movie_id,
			source_url = EXCLUDED.source_url,
			raw_number = EXCLUDED.raw_number,
			normalized_number = EXCLUDED.normalized_number,
			confidence = GREATEST(supplement_movie_identities.confidence, EXCLUDED.confidence)
	`, supplementID, item.Source, item.SourceMovieID, nullEmpty(item.SourceURL), nullEmpty(item.RawNumber), nullEmpty(item.NormalizedNumber), confidence)
	if err != nil {
		return ResolveOutcome{}, err
	}

	actressName := item.SourceActorName
	if actressName == "" && len(item.ActorNames) > 0 {
		actressName = item.ActorNames[0]
	}
	if actressName != "" {
		_, err = tx.Exec(ctx, `
			INSERT INTO supplement_movie_actresses (
				supplement_movie_id, local_actress_id, source, source_actor_id, actress_name, ordinality
			) VALUES ($1,$2,$3,$4,$5,1)
			ON CONFLICT (supplement_movie_id, source, actor_identity_key) DO UPDATE SET
				local_actress_id = COALESCE(supplement_movie_actresses.local_actress_id, EXCLUDED.local_actress_id),
				actress_name = EXCLUDED.actress_name,
				ordinality = COALESCE(supplement_movie_actresses.ordinality, EXCLUDED.ordinality)
		`, supplementID, item.LocalActressID, item.Source, nullEmpty(item.SourceActorID), actressName)
		if err != nil {
			return ResolveOutcome{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return ResolveOutcome{}, err
	}
	return ResolveOutcome{SupplementMovieID: supplementID, CreatedSupplement: created, MatchedContentID: matchedContentID}, nil
}

func findR18ContentID(ctx context.Context, tx pgx.Tx, normalizedNumber string) (string, error) {
	if normalizedNumber == "" {
		return "", nil
	}
	var contentID string
	err := tx.QueryRow(ctx, `
		SELECT content_id
		FROM derived_video
		WHERE regexp_replace(upper(COALESCE(dvd_id, '')), '[-_[:space:]]', '', 'g') = $1
		   OR upper(content_id) = $1
		ORDER BY release_date DESC NULLS LAST, content_id DESC
		LIMIT 1
	`, normalizedNumber).Scan(&contentID)
	if err == pgx.ErrNoRows {
		return "", nil
	}
	return contentID, err
}

func (r *supplementRepository) RefreshResolvedActress(ctx context.Context, actressID int) (int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM resolved_video_actresses WHERE local_actress_id = $1`, actressID); err != nil {
		return 0, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO resolved_videos (
			resolved_id, primary_content_id, supplement_movie_id, canonical_number, dvd_id,
			title_en, title_ja, runtime_mins, release_date,
			jacket_thumb_url, jacket_full_url, sample_url, service_code,
			data_origin, completeness_score, updated_at
		)
		SELECT
			'r18:' || v.content_id,
			v.content_id,
			NULL,
			regexp_replace(upper(COALESCE(v.dvd_id, v.content_id)), '[-_[:space:]]', '', 'g'),
			v.dvd_id,
			v.title_en,
			v.title_ja,
			v.runtime_mins,
			v.release_date,
			v.jacket_thumb_url,
			v.jacket_full_url,
			v.sample_url,
			v.service_code,
			'r18',
			(CASE WHEN v.title_ja IS NOT NULL OR v.title_en IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN v.release_date IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN v.jacket_thumb_url IS NOT NULL THEN 1 ELSE 0 END),
			NOW()
		FROM derived_video v
		JOIN derived_video_actress va ON va.content_id = v.content_id
		WHERE va.actress_id = $1
		ON CONFLICT (resolved_id) DO UPDATE SET
			primary_content_id = EXCLUDED.primary_content_id,
			canonical_number = EXCLUDED.canonical_number,
			dvd_id = EXCLUDED.dvd_id,
			title_en = EXCLUDED.title_en,
			title_ja = EXCLUDED.title_ja,
			runtime_mins = EXCLUDED.runtime_mins,
			release_date = EXCLUDED.release_date,
			jacket_thumb_url = EXCLUDED.jacket_thumb_url,
			jacket_full_url = EXCLUDED.jacket_full_url,
			sample_url = EXCLUDED.sample_url,
			service_code = EXCLUDED.service_code,
			data_origin = EXCLUDED.data_origin,
			completeness_score = EXCLUDED.completeness_score,
			updated_at = NOW()
	`, actressID)
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO resolved_video_actresses (resolved_id, local_actress_id, actress_name, ordinality, source)
		SELECT
			'r18:' || va.content_id,
			va.actress_id,
			COALESCE(a.name_kanji, a.name_romaji, a.name_kana, 'unknown'),
			va.ordinality,
			'r18dev'
		FROM derived_video_actress va
		JOIN derived_actress a ON a.id = va.actress_id
		WHERE va.actress_id = $1
		ON CONFLICT (resolved_id, source, actress_name) DO UPDATE SET
			local_actress_id = EXCLUDED.local_actress_id,
			ordinality = EXCLUDED.ordinality
	`, actressID)
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO resolved_videos (
			resolved_id, primary_content_id, supplement_movie_id, canonical_number, dvd_id,
			title_en, title_ja, runtime_mins, release_date,
			jacket_thumb_url, jacket_full_url, sample_url, service_code,
			data_origin, completeness_score, updated_at
		)
		SELECT
			'supp:' || sm.id::text,
			NULL,
			sm.id,
			sm.canonical_number,
			sm.canonical_number,
			NULL,
			sm.title,
			NULL,
			sm.release_date,
			sm.cover_url,
			sm.cover_url,
			NULL,
			'supplement',
			'supplement',
			(CASE WHEN sm.title IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN sm.release_date IS NOT NULL THEN 1 ELSE 0 END) +
			(CASE WHEN sm.cover_url IS NOT NULL THEN 1 ELSE 0 END),
			NOW()
		FROM supplement_movies sm
		JOIN supplement_movie_actresses sma ON sma.supplement_movie_id = sm.id
		WHERE sma.local_actress_id = $1
		  AND sm.matched_content_id IS NULL
		ON CONFLICT (resolved_id) DO UPDATE SET
			supplement_movie_id = EXCLUDED.supplement_movie_id,
			canonical_number = EXCLUDED.canonical_number,
			dvd_id = EXCLUDED.dvd_id,
			title_ja = EXCLUDED.title_ja,
			release_date = EXCLUDED.release_date,
			jacket_thumb_url = EXCLUDED.jacket_thumb_url,
			jacket_full_url = EXCLUDED.jacket_full_url,
			service_code = EXCLUDED.service_code,
			data_origin = EXCLUDED.data_origin,
			completeness_score = EXCLUDED.completeness_score,
			updated_at = NOW()
	`, actressID)
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO resolved_video_actresses (resolved_id, local_actress_id, actress_name, ordinality, source)
		SELECT
			'supp:' || sm.id::text,
			sma.local_actress_id,
			sma.actress_name,
			sma.ordinality,
			sma.source
		FROM supplement_movies sm
		JOIN supplement_movie_actresses sma ON sma.supplement_movie_id = sm.id
		WHERE sma.local_actress_id = $1
		  AND sm.matched_content_id IS NULL
		ON CONFLICT (resolved_id, source, actress_name) DO UPDATE SET
			local_actress_id = EXCLUDED.local_actress_id,
			ordinality = EXCLUDED.ordinality
	`, actressID)
	if err != nil {
		return 0, err
	}

	var refreshed int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM resolved_video_actresses WHERE local_actress_id = $1`, actressID).Scan(&refreshed); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return refreshed, nil
}

func (r *supplementRepository) ListResolvedActressVideos(ctx context.Context, q ResolvedActressVideoQuery) ([]Video, int, error) {
	whereClause := "WHERE rva.local_actress_id = $1"
	args := []interface{}{q.ActressID}
	argIndex := 2

	if q.ServiceCode != "" {
		whereClause += fmt.Sprintf(" AND rv.service_code = $%d", argIndex)
		args = append(args, q.ServiceCode)
		argIndex++
	}
	if q.Year > 0 {
		whereClause += fmt.Sprintf(" AND EXTRACT(YEAR FROM rv.release_date) = $%d", argIndex)
		args = append(args, q.Year)
		argIndex++
	}

	var totalCount int
	countQuery := `SELECT COUNT(*) FROM resolved_video_actresses rva JOIN resolved_videos rv ON rv.resolved_id = rva.resolved_id ` + whereClause
	if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&totalCount); err != nil {
		return nil, 0, err
	}

	orderClause := parseResolvedSortClause(q.SortBy)
	offset := (q.Page - 1) * q.PageSize
	args = append(args, q.PageSize, offset)
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
		SELECT rv.resolved_id, rv.primary_content_id, rv.dvd_id, rv.canonical_number,
		       rv.title_en, rv.title_ja, rv.runtime_mins, rv.release_date,
		       rv.jacket_thumb_url, rv.service_code, rv.data_origin
		FROM resolved_video_actresses rva
		JOIN resolved_videos rv ON rv.resolved_id = rva.resolved_id
		%s
		%s
		LIMIT $%d OFFSET $%d
	`, whereClause, orderClause, argIndex, argIndex+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	videos := []Video{}
	for rows.Next() {
		v, err := scanResolvedVideoRow(rows)
		if err == nil {
			videos = append(videos, v)
		}
	}
	return videos, totalCount, rows.Err()
}

func scanResolvedVideoRow(row pgx.Row) (Video, error) {
	var v Video
	var resolvedID string
	var primaryContentID *string
	var releaseDate interface{}
	var serviceCode *string
	err := row.Scan(
		&resolvedID, &primaryContentID, &v.DvdID, &v.CanonicalNumber,
		&v.TitleEn, &v.TitleJa, &v.RuntimeMins, &releaseDate,
		&v.JacketThumbURL, &serviceCode, &v.DataOrigin,
	)
	if err != nil {
		return v, err
	}
	v.ResolvedID = resolvedID
	if primaryContentID != nil && *primaryContentID != "" {
		v.ContentID = *primaryContentID
	} else {
		v.ContentID = resolvedID
	}
	if serviceCode != nil {
		v.ServiceCode = *serviceCode
	}
	if releaseDate != nil {
		if td, ok := releaseDate.(time.Time); ok {
			s := td.Format("2006-01-02")
			v.ReleaseDate = &s
		}
	}
	return v, nil
}

func parseResolvedSortClause(sortBy string) string {
	if sortBy == "" {
		return "ORDER BY rv.release_date DESC NULLS LAST, rv.resolved_id DESC"
	}
	allowed := map[string]string{
		"release_date": "rv.release_date",
		"content_id":   "rv.resolved_id",
		"dvd_id":       "rv.dvd_id",
		"title_en":     "rv.title_en",
		"title_ja":     "rv.title_ja",
		"runtime_mins": "rv.runtime_mins",
	}
	var clauses []string
	for _, part := range strings.Split(sortBy, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		field := part
		dir := "ASC"
		if idx := strings.LastIndex(part, ":"); idx > 0 {
			field = part[:idx]
			if strings.ToLower(part[idx+1:]) == "desc" {
				dir = "DESC"
			}
		}
		column, ok := allowed[field]
		if !ok {
			continue
		}
		clause := column + " " + dir
		if field == "release_date" || field == "runtime_mins" {
			clause += " NULLS LAST"
		}
		clauses = append(clauses, clause)
	}
	if len(clauses) == 0 {
		return "ORDER BY rv.release_date DESC NULLS LAST, rv.resolved_id DESC"
	}
	return "ORDER BY " + strings.Join(clauses, ", ")
}

func nullEmpty(v string) interface{} {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}
```

- [ ] **Step 2: Run focused compile tests**

Run:

```bash
go test ./... -run 'TestNormalizeMovieNumber|TestSupplementActressFilmography|TestAVBaseGetAllTalentFilmography' -v
```

Expected: PASS.

- [ ] **Step 3: Run full package tests**

Run:

```bash
go test ./...
```

Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add repository_supplement.go
git commit -m "feat: add supplement repository and resolved refresh"
```

---

### Task 6: Add resolved actor-video query path

**Files:**
- Modify: `models.go`
- Modify: `handler_actress.go`

- [ ] **Step 1: Modify the `Video` model**

In `models.go`, change the `Video` struct near the top to include resolved/provenance fields:

```go
type Video struct {
	ContentID       string    `json:"content_id"`
	ResolvedID      string    `json:"resolved_id,omitempty"`
	CanonicalNumber *string   `json:"canonical_number,omitempty"`
	DataOrigin      string    `json:"data_origin,omitempty"`
	DvdID           *string   `json:"dvd_id,omitempty"`
	TitleEn         *string   `json:"title_en,omitempty"`
	TitleJa         *string   `json:"title_ja,omitempty"`
	CommentEn       *string   `json:"comment_en,omitempty"`
	CommentJa       *string   `json:"comment_ja,omitempty"`
	RuntimeMins     *int      `json:"runtime_mins,omitempty"`
	ReleaseDate     *string   `json:"release_date,omitempty"`
	SampleURL       *string   `json:"sample_url,omitempty"`
	MakerID         *int      `json:"maker_id,omitempty"`
	LabelID         *int      `json:"label_id,omitempty"`
	SeriesID        *int      `json:"series_id,omitempty"`
	JacketFullURL   *string   `json:"jacket_full_url,omitempty"`
	JacketThumbURL  *string   `json:"jacket_thumb_url,omitempty"`
	GalleryFirst    *string   `json:"gallery_thumb_first,omitempty"`
	GalleryLast     *string   `json:"gallery_thumb_last,omitempty"`
	SiteID          int       `json:"site_id"`
	ServiceCode     string    `json:"service_code"`
	Maker           *Maker    `json:"maker,omitempty"`
	Label           *Label    `json:"label,omitempty"`
	Series          *Series   `json:"series,omitempty"`
	Actresses       []Actress `json:"actresses,omitempty"`
	Categories      []Category `json:"categories,omitempty"`
	Directors       []Director `json:"directors,omitempty"`
	Actors          []Actor    `json:"actors,omitempty"`
	Authors         []Author   `json:"authors,omitempty"`
}
```

Keep the existing fields and JSON tags exactly as above so existing responses remain compatible. New fields are omitted unless the resolved path sets them.

- [ ] **Step 2: Modify `getActressVideos` to branch on `include_supplement=1`**

At the start of `getActressVideos` in `handler_actress.go`, insert this before the existing ID parsing logic:

```go
func getActressVideos(c *gin.Context) {
	if c.Query("include_supplement") == "1" {
		getResolvedActressVideos(c)
		return
	}

	idStr := c.Param("id")
```

Do not remove the existing r18-only code below the inserted branch.

- [ ] **Step 3: Add resolved handler helper**

Append this function to `handler_actress.go` after `getActressVideos`:

```go
func getResolvedActressVideos(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id must be a positive integer"})
		return
	}

	page := getQueryInt(c, "page", 1)
	pageSize := getQueryInt(c, "page_size", 20)
	serviceCode := c.Query("service_code")
	year := getQueryInt(c, "year", 0)
	sortBy := c.Query("sort_by")

	if pageSize > 100 {
		pageSize = 100
	}
	if page < 1 {
		page = 1
	}

	unsupported := []string{"maker_id", "maker_name", "category_id", "category_name"}
	for _, key := range unsupported {
		if c.Query(key) != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": key + " is not supported with include_supplement=1 in the MVP"})
			return
		}
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	repo := newSupplementRepository(pool)
	videos, totalCount, err := repo.ListResolvedActressVideos(ctx, ResolvedActressVideoQuery{
		ActressID:   id,
		Page:        page,
		PageSize:    pageSize,
		ServiceCode: serviceCode,
		Year:        year,
		SortBy:      sortBy,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	for i := range videos {
		enrichVideoLight(&videos[i])
	}

	c.JSON(http.StatusOK, PaginatedResponse{
		Data:       videos,
		Page:       page,
		PageSize:   pageSize,
		TotalCount: totalCount,
		TotalPages: (totalCount + pageSize - 1) / pageSize,
	})
}
```

- [ ] **Step 4: Run tests and build**

Run:

```bash
go test ./... && go build ./...
```

Expected: both commands pass.

- [ ] **Step 5: Commit**

```bash
git add models.go handler_actress.go
git commit -m "feat: query resolved actress videos when requested"
```

---

### Task 7: Add supplement ingestion endpoint

**Files:**
- Create: `handler_supplement.go`
- Modify: `main.go`

- [ ] **Step 1: Create supplement handler**

Create `handler_supplement.go`:

```go
package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

func supplementActressFilmography(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id must be a positive integer"})
		return
	}

	source := c.DefaultQuery("source", avbaseSourceName)
	if source != avbaseSourceName {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported supplement source: " + source})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()

	service := NewFilmographyService(NewAVBaseClient(), newSupplementRepository(pool))
	result, err := service.SupplementActressFilmography(ctx, id)
	if err != nil {
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			c.JSON(http.StatusNotFound, gin.H{"error": "actress not found"})
		case errors.Is(err, ErrActressNameMissing):
			c.JSON(http.StatusBadRequest, gin.H{"error": "actress has no usable name"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}

	c.JSON(http.StatusOK, result)
}
```

- [ ] **Step 2: Register route**

In `main.go`, after the actress endpoints block, add:

```go
	// Supplement endpoints
	r.POST("/api/v1/supplement/actresses/:id/filmography", supplementActressFilmography)
```

The surrounding section should look like:

```go
	// Actress endpoints
	r.GET("/api/v1/actresses", listActresses)
	r.GET("/api/v1/actresses/:id", getActress)
	r.GET("/api/v1/actresses/:id/videos", getActressVideos)
	r.POST("/api/v1/actresses/batch_videos", batchActressVideos)

	// Supplement endpoints
	r.POST("/api/v1/supplement/actresses/:id/filmography", supplementActressFilmography)
```

- [ ] **Step 3: Run tests and build**

Run:

```bash
go test ./... && go build ./...
```

Expected: both commands pass.

- [ ] **Step 4: Commit**

```bash
git add handler_supplement.go main.go
git commit -m "feat: add actress filmography supplement endpoint"
```

---

### Task 8: Document API and run manual smoke checks

**Files:**
- Modify: `API.md`

- [ ] **Step 1: Update API.md database section**

Add this subsection under `## 数据库结构` after the existing r18.dev table descriptions:

```markdown
### supplement / resolved tables

JavInfoApi can optionally use a multi-source supplement layer. r18.dev `derived_*` tables remain read-only. Supplement data flows through:

| Layer | Tables | Purpose |
|------|--------|---------|
| source | `source_fetch_jobs`, `source_filmography_items`, `source_movie_details` | Stores what each external source returned |
| supplement canonical | `supplement_movies`, `supplement_movie_identities`, `supplement_movie_actresses`, `supplement_movie_field_values` | Resolves whether source records refer to the same movie |
| resolved | `resolved_videos`, `resolved_video_actresses` | Materialized API query layer for stable sorting and pagination |
```

- [ ] **Step 2: Document ingestion endpoint**

Add this subsection under `## 接口列表` near the actress endpoints:

```markdown
#### 补全演员作品列表

**接口**: `POST /api/v1/supplement/actresses/{id}/filmography`

**描述**: 从外部 filmography provider 拉取指定演员的作品列表，写入 source/supplement 表，并刷新该演员的 resolved 影片列表。

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| source | string | 否 | 补全来源，MVP 仅支持 `avbase` | `source=avbase` |

**响应示例**:

```json
{
  "actress_id": 12345,
  "actress_name": "糸井瑠花",
  "source": "avbase",
  "total_found": 112,
  "source_inserted": 112,
  "source_updated": 0,
  "supplement_created": 45,
  "matched_r18": 67,
  "resolved_refreshed": 112
}
```
```

- [ ] **Step 3: Document resolved actor videos option**

In the existing actress videos endpoint documentation, add this parameter row:

```markdown
| include_supplement | string | 否 | 传 `1` 时查询 resolved 物化层，返回 r18.dev + supplement 影片 | `include_supplement=1` |
```

Also add this note below the parameter table:

```markdown
当 `include_supplement=1` 时，响应中的影片可能包含：

- `data_origin: "r18"` — r18.dev 主库影片；
- `data_origin: "supplement"` — 仅存在于补充层的影片；
- `resolved_id` — resolved 层唯一 ID；
- `canonical_number` — 补充层归一化番号。

MVP 阶段 `include_supplement=1` 支持 `page`、`page_size`、`service_code`、`year`、`sort_by`。`maker_id`、`maker_name`、`category_id`、`category_name` 会返回 `400`。
```

- [ ] **Step 4: Run verification commands**

Run:

```bash
go test ./... && go build ./... && go vet ./...
```

Expected: all commands pass.

- [ ] **Step 5: Apply schema to development database**

Run:

```bash
psql "postgres://${DB_USER:-kongmei}:${DB_PASSWORD:-}@${DB_HOST:-localhost}:${DB_PORT:-5432}/${DB_NAME:-r18}" -v ON_ERROR_STOP=1 -f docs/sql/001_multi_source_supplement.sql
```

Expected: schema applies successfully.

- [ ] **Step 6: Start server for smoke testing**

Run:

```bash
go run .
```

Expected: server logs `Server starting on 0.0.0.0:18080`.

- [ ] **Step 7: In a second terminal, smoke test health**

Run:

```bash
curl -s http://localhost:18080/health
```

Expected:

```json
{"status":"healthy"}
```

- [ ] **Step 8: Smoke test supplement ingestion with a known actress ID**

Replace `12345` with a real `derived_actress.id` for the actor being validated:

```bash
curl -s -X POST 'http://localhost:18080/api/v1/supplement/actresses/12345/filmography?source=avbase'
```

Expected response shape:

```json
{
  "actress_id": 12345,
  "actress_name": "糸井瑠花",
  "source": "avbase",
  "total_found": 112,
  "source_inserted": 112,
  "source_updated": 0,
  "supplement_created": 45,
  "matched_r18": 67,
  "resolved_refreshed": 112
}
```

Counts will vary by actress and current database content. The required success criteria are HTTP 200, `source: "avbase"`, `total_found > 0`, and `resolved_refreshed > 0`.

- [ ] **Step 9: Smoke test resolved actress videos**

Use the same actress ID:

```bash
curl -s 'http://localhost:18080/api/v1/actresses/12345/videos?include_supplement=1&page=1&page_size=20'
```

Expected response shape:

```json
{
  "data": [
    {
      "content_id": "r18:or-real-content-id-or-supp-id",
      "resolved_id": "supp:1",
      "canonical_number": "ABP588",
      "data_origin": "supplement",
      "dvd_id": "ABP588",
      "title_ja": "sample title",
      "release_date": "2024-01-02",
      "service_code": "supplement"
    }
  ],
  "page": 1,
  "page_size": 20,
  "total_count": 112,
  "total_pages": 6
}
```

The required success criteria are HTTP 200, stable pagination fields, and at least one row with `data_origin` set when supplement data exists.

- [ ] **Step 10: Commit docs**

```bash
git add API.md
git commit -m "docs: document multi-source supplement API"
```

---

## Self-Review Checklist

- Spec coverage: The plan covers AVBase filmography ingestion, source tables, supplement identity resolution, resolved actor-video materialization, opt-in API query, endpoint docs, and verification.
- Placeholder scan: No unresolved placeholders are required for implementation. The only caller-supplied value is the real actress ID in smoke tests.
- Type consistency: `FilmographyProvider`, `FilmographyStore`, `FilmographyItem`, `ResolveOutcome`, `SupplementFilmographyResult`, and `ResolvedActressVideoQuery` are introduced before repository, handler, and tests use them.
- Scope: FANZA/JavBus detail enrichment, scheduler, full resolved backfill, and direct r18.dev writes are intentionally outside this MVP.
