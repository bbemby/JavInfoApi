# MetaTube Parity Multi-Source Provider Design

## Goal

JavInfoApi should reach and then exceed MetaTube-style metadata completion while keeping JavHub's stronger local catalog and list experience. The system should use multiple external sources to search, fetch, merge, and materialize movie metadata into one stable JavHub-facing shape.

The design deliberately borrows MetaTube's proven provider ideas, but does not embed MetaTube's engine as the runtime. JavInfoApi keeps its own source, supplement, and resolved layers so local `content_id`, r18-derived rows, and JavHub pagination remain authoritative.

## Current Reality

The current production path is still AVBase-first:

- AVBase is the only runtime provider for actor filmography.
- AVBase is the only runtime provider for movie detail jobs.
- `SourceRegistry` already describes `avbase`, `fanza`, `mgstage`, `javbus`, and `jav321`, but handler factories only instantiate AVBase.
- `FieldResolver` exists as a policy primitive, but the materialized resolved rows still mostly use direct upsert logic.
- MetaTube-style candidate generation has started for r18 content IDs, but cross-source search and candidate scoring are not yet implemented.

This design turns those existing pieces into a real multi-source pipeline.

## Source Roles

Use the chicken/egg split consistently:

| Source | Chicken catalog role | Egg detail role | Priority notes |
|---|---:|---:|---|
| AVBase | Strong | Medium | Best current actor filmography source. Keep as catalog expander and fallback detail source. |
| FANZA/DMM | Medium | Very strong | Official Japanese commercial metadata. First provider to add after AVBase. |
| MGStage | Medium | Strong | Important for MGS, amateur, and maker-specific digital works. |
| JavBus | Medium | Medium | Broad cross-check source for categories, actress lists, covers, and candidate discovery. |
| Jav321 | Weak/medium | Medium | Fallback detail/search source when official sources miss. |
| FC2-specific providers | Strong for FC2 | Strong for FC2 | Separate identity rules; do not force ordinary DVD formatting. |
| Site-native uncensored sources | Strong for own site | Strong for own site | Caribbean, 1Pondo, 10Musume, Heyzo, TokyoHot, etc. should remain site-ID driven. |

Initial implementation order:

1. FANZA/DMM detail and search.
2. Multi-source search and detail job orchestration.
3. MGStage detail and search.
4. JavBus detail/search fallback.
5. Jav321 fallback.
6. FC2 and site-native providers as separate identity families.

## Provider Interfaces

Keep small interfaces around the current normalized DTOs:

```go
type FilmographyProvider interface {
    Source() string
    GetAllTalentFilmography(ctx context.Context, name string) ([]FilmographyItem, error)
}

type SearchProvider interface {
    Source() string
    SearchMovie(ctx context.Context, keyword string) ([]MovieSearchCandidate, error)
}

type DetailProvider interface {
    Source() string
    FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error)
}
```

`MovieSearchCandidate` should be introduced as the search boundary:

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

Providers may use MetaTube code as a reference for URL patterns, parsing, and normalization, but provider DTOs stay private. Only normalized types cross into repository and resolver code.

## Provider Factory

Replace AVBase-only switches with a provider registry that can instantiate capability-specific providers:

```text
source string
 -> SourceDescriptor
 -> provider factory
 -> SearchProvider / DetailProvider / FilmographyProvider
```

Rules:

- If a source is listed in `SourceRegistry` but lacks a runtime factory, APIs should report `source capability not implemented`, not `unsupported source`.
- Batch jobs should accept `source=all` for multi-source enrichment.
- Single-source jobs remain possible for debugging.
- Runtime providers must use the configured source proxy.

## Identity Model

Keep these roles distinct:

- `content_id`: local/r18 unique movie identity. Never overwrite it with provider IDs.
- `dvd_id`: user-facing display number, such as `SIVR-397`.
- `canonical_number`: conservative supplement grouping key, such as `SIVR397`.
- `source_movie_id`: provider-native stable identity, such as `fanza:sivr00397`, `avbase:leo:UMD-1010`, or `mgstage:SIRO-5637`.

MetaTube's provider-id idea maps to our `source + source_movie_id`, but JavInfoApi stores it in relational source tables rather than relying on a single engine object.

Candidate generation should be explicit:

```text
SIVR-397
 -> canonical SIVR397
 -> r18 content candidates sivr397, sivr0397, sivr00397
 -> provider search keywords SIVR-397, SIVR397, sivr00397
```

Automatic matching requires a single high-confidence candidate. Ambiguous candidates stay as separate source identities until reviewed or resolved by more evidence.

## Multi-Source Data Flow

### Catalog Expansion

```text
actor id
 -> local actress row
 -> FilmographyProvider, initially AVBase
 -> source_filmography_items
 -> supplement_movies / supplement_movie_identities
 -> resolved_video_actresses
 -> resolved_videos
```

Catalog expansion should remain conservative. A source can create a supplement-only movie, but should not override r18 identity unless matching is unique.

### Detail Completion

```text
supplement movie or r18 movie
 -> identity candidates
 -> SearchProvider per source
 -> candidate scoring
 -> DetailProvider per accepted candidate
 -> source_movie_details
 -> supplement_movie_field_values
 -> FieldResolver
 -> resolved_videos
```

Detail completion should work for both supplement-only movies and r18 movies with missing fields.

## Candidate Scoring

Score search candidates before fetching details:

| Signal | Weight |
|---|---:|
| Exact normalized number match | High |
| Known r18 content ID candidate match | High |
| Display DVD ID match | High |
| Release date agreement | Medium |
| Title similarity | Medium |
| Actress overlap | Medium |
| Source priority | Medium |
| Cover/detail completeness | Low before fetch, medium after fetch |

Thresholds:

- `>= 0.90`: safe auto detail fetch and merge.
- `0.70 - 0.89`: fetch detail but keep merge conservative if identity conflicts.
- `< 0.70`: store as source candidate only if useful for diagnostics; do not merge.

The first version can implement deterministic scoring rather than a complex fuzzy model.

## Field Resolution

Materialization should use `FieldResolver` instead of last-write-wins. Field-specific default priority:

| Field | Preferred sources |
|---|---|
| title | FANZA/DMM, MGStage, site-native official, AVBase, JavBus, Jav321 |
| release_date | FANZA/DMM, MGStage, site-native official, AVBase, JavBus |
| runtime_mins | FANZA/DMM, MGStage, site-native official, JavBus, AVBase |
| cover | FANZA/DMM, MGStage, site-native official, JavBus, AVBase |
| maker/label/series | FANZA/DMM, MGStage, site-native official, JavBus, AVBase |
| categories | FANZA/DMM, MGStage, site-native official, JavBus, Jav321, AVBase |
| actresses | local r18 mapping, official source, AVBase, JavBus, Jav321 |
| sample images/video | FANZA/DMM, MGStage, site-native official, JavBus |

For r18 rows, existing r18 values are not blindly replaced. Missing fields are filled; conflicting fields require higher source priority and confidence.

## API Additions

Keep current JavHub-facing actor/video APIs stable. Add supplement APIs for orchestration:

- `POST /api/v1/supplement/movies/search/jobs`
  - Starts candidate search for one movie or number.
- `POST /api/v1/supplement/movies/detail/jobs?source=all`
  - Enriches one movie from all suitable providers.
- `POST /api/v1/supplement/movies/detail/jobs/batch?source=all`
  - Fills low-completeness rows.
- `GET /api/v1/supplement/movies/:id/sources`
  - Diagnostics: source identities, field values, chosen field source, and rejected candidates.
- `GET /api/v1/supplement/sources`
  - Shows source capability and runtime implementation status.

OpenAPI should be updated when each endpoint lands.

## JavHub Behavior

JavHub should remain source-neutral in normal views:

- Actor pages show unified resolved movie data.
- Supplement management can show provider status, completeness, and source diagnostics.
- Detail/job controls should allow `source=all` plus source-specific debug runs.
- The UI should expose provenance only in management/debug surfaces, not ordinary movie cards.

## Error Handling

Provider failures should be isolated:

- One provider failure does not fail `source=all`.
- Jobs record per-source errors.
- HTTP 403, region blocks, stale build IDs, parser mismatches, and rate limits should have distinct error types when feasible.
- Batch workers should avoid creating many immediate concurrency failures; if a token is unavailable, queue or skip with a retryable status.

The current AVBase detail fixes show why parser mismatches must be captured as provider-specific errors with raw source diagnostics preserved.

## Implementation Phases

### Phase 1: FANZA Foundation

- Add `SearchProvider` and `MovieSearchCandidate`.
- Add runtime provider factory and capability-specific constructors.
- Implement FANZA/DMM search/detail using MetaTube as a reference.
- Map FANZA results into `source_movie_details` and field values.
- Add `source=all` detail job orchestration for AVBase + FANZA.

### Phase 2: Resolver Integration

- Refactor resolved movie materialization to use `FieldResolver`.
- Store and optionally expose chosen field provenance.
- Add diagnostics endpoint for source identities and field candidates.
- Update JavHub supplement management to show source coverage and completeness.

### Phase 3: MGStage and JavBus

- Implement MGStage search/detail.
- Implement JavBus search/detail.
- Add candidate scoring across providers.
- Add batch retry behavior that avoids concurrency-limit job spam.

### Phase 4: Fallback and Site Families

- Implement Jav321 fallback.
- Add FC2-specific identity and providers.
- Add site-native uncensored providers with site-specific IDs.
- Add actor-resolve where a source needs actor IDs for stronger catalog expansion.

## Acceptance Criteria

The multi-source system is considered MetaTube-parity-plus when:

- `source=all` can search and enrich known DVD IDs through multiple providers.
- FANZA/DMM fields override AVBase for official fields when both exist.
- AVBase remains capable of catalog expansion and fallback detail completion.
- Supplement-only movies such as `UMD-1010` can be enriched with date, runtime, cover, maker, categories, and actors.
- r18 movies with missing fields can be filled without changing their `content_id`.
- Ambiguous matches are not auto-merged.
- JavHub actor pages remain fast and source-neutral.
- Supplement management can explain which source supplied each field.

## Out Of Scope For The First Implementation Plan

- Manual merge UI.
- Machine-learning candidate scoring.
- Full image processing or cropping parity with MetaTube.
- Translation and review aggregation.
- Direct dependency on MetaTube's engine package.
