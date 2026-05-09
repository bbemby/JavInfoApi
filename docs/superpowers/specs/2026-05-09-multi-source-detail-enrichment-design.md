# Multi-Source Detail Enrichment Design

## Goal

JavInfoApi should evolve from AVBase-only filmography supplement into a multi-source metadata enrichment system. Source providers fetch raw data, a normalized source layer preserves that data, a canonical supplement layer merges identities, and a resolver emits one stable video shape for JavHub.

## Terms

- Chicken: a source capability that can create or expand a movie catalog, usually actor filmography or site catalog traversal.
- Egg: a source capability that can enrich known movies with fields such as title, cover, maker, label, series, categories, runtime, actresses, samples, and trailers.
- Canonical number: uppercase, separator-free identity key such as `SIVR438`.
- DVD ID: user-facing display number such as `SIVR-438`.
- Source movie ID: provider-native identity such as `avbase:prestige:SIVR-438` or `fanza:sivr00438`.

## Current State

The current MVP has a working AVBase filmography path:

1. `AVBaseClient` fetches actor works.
2. `FilmographyService` stores `FilmographyItem` rows.
3. `supplementRepository.ResolveFilmographyItem` maps them into `supplement_movies`.
4. `RefreshResolvedActress` materializes `resolved_videos`.
5. JavHub proxies supplement endpoints and displays the result.

The main gaps are:

- `resolved_videos.dvd_id` for supplement-only rows currently mirrors `canonical_number`, so `SIVR438` appears where `SIVR-438` should appear.
- `source_movie_details` exists in schema but no detail provider populates it.
- `supplement_movie_field_values` stores some filmography-derived fields but not a full source-by-source detail field set.
- Provider capabilities are not explicit; each handler currently assumes AVBase.
- Field conflict resolution is implicit rather than policy-driven.

## Architecture

The second-stage pipeline is:

```text
Source Provider
  -> Provider DTO
  -> Normalized Source Record
  -> source_filmography_items / source_movie_details
  -> supplement_movies / supplement_movie_identities
  -> supplement_movie_field_values
  -> Field Resolver
  -> resolved_videos / resolved_video_actresses
  -> JavHub
```

Providers never output JavHub response objects directly. They only implement capabilities and convert provider-native data into normalized source records. The resolver owns the final API shape.

## Provider Capabilities

Introduce explicit source capabilities:

- `FilmographyProvider`: actor filmography and catalog expansion. This is the chicken path.
- `DetailProvider`: detail enrichment for a known movie identity. This is the egg path.
- `SearchProvider`: lookup candidates by DVD ID, canonical number, title, or provider-specific ID.
- `ActorResolver`: maps local actress identities to provider-native actor IDs when available.

Every provider registers a `SourceDescriptor`:

```go
type SourceDescriptor struct {
    Source       string
    DisplayName  string
    Filmography  bool
    Detail       bool
    Search       bool
    ActorResolve bool
    Priority     map[string]int
}
```

Priorities are field-specific. A source can be weak for catalog creation but strong for one field.

## Initial Source Matrix

| Source | Chicken | Egg | Notes |
|---|---:|---:|---|
| AVBase | strong | medium | Already works for actor filmography; detail support should be added from work pages when stable. |
| FANZA/DMM | medium | strong | Official source for Japanese commercial DVD/digital metadata: title, cover, maker, label, series, category, runtime, release date. |
| MGStage | medium | strong | Important for MGS-exclusive and maker-specific digital works. |
| JavBus | medium | medium | Broad fallback source. Use lower confidence than official sources. |
| Jav321 | weak/medium | medium | Useful fallback for search/detail when official source misses. |
| JavDB | pending | strong | Good detail source if access constraints are acceptable. Keep optional. |
| FC2 sources | strong for FC2 | strong for FC2 | Use FC2-specific identity rules. Do not force DVD style matching. |
| Caribbean/1Pondo/10Musume/Heyzo/TokyoHot | strong for own site | strong for own site | Treat as site-native catalogs with site-specific IDs. |

## Identity Rules

The normalized identity layer must store all three identity forms:

- `canonical_number`: normalized matching key, e.g. `SIVR438`.
- `dvd_id`: display key, e.g. `SIVR-438`.
- `source_movie_id`: provider-native stable key, e.g. `avbase:prestige:SIVR-438`.

Rules:

- `canonical_number` remains uppercase and separator-free.
- `dvd_id` should preserve or reconstruct a readable DVD form when the source provides a usable number.
- `source_movie_id` is never used as display text unless no other identity exists.
- FC2 and site-native uncensored IDs must use source-specific formatters.

## Detail Model

Add a normalized detail type:

```go
type MovieDetail struct {
    Source           string
    SourceMovieID    string
    SourceURL        string
    RawNumber        string
    NormalizedNumber string
    DisplayNumber    string
    Title            string
    ReleaseDate      *time.Time
    RuntimeMins      *int
    MakerName        string
    LabelName        string
    SeriesName       string
    CategoryNames    []string
    ActorNames       []string
    CoverURL         string
    CoverThumbURL    string
    SampleImageURLs  []string
    SampleMovieURL   string
    RawData          json.RawMessage
    FetchedAt        time.Time
}
```

Provider DTO structs stay private to each provider file. Only `MovieDetail` crosses provider boundaries.

## Storage

Use existing tables first:

- `source_movie_details` stores one source detail row per `source + source_movie_id`.
- `supplement_movie_field_values` stores field-level values for resolver input.
- `supplement_movies` stores canonical identity and compact summary fields.
- `resolved_videos` stores the JavHub-facing materialized video row.

If `source_movie_details.raw_data` is not enough for arrays such as sample images, store JSON strings in `supplement_movie_field_values` initially and add dedicated tables only when query needs demand them.

## Field Resolution

Add a field resolver that chooses the final value per field based on:

1. Manual override, if added later.
2. Higher field-specific source priority.
3. Higher confidence.
4. Newer `fetched_at`.
5. Existing non-empty resolved value, as a stability tie-breaker.

Initial priority defaults:

| Field | Priority |
|---|---|
| title | FANZA/DMM, MGStage, site-native official, AVBase, JavBus, Jav321 |
| release_date | FANZA/DMM, MGStage, site-native official, AVBase, JavBus |
| runtime_mins | FANZA/DMM, MGStage, site-native official, JavBus |
| cover | FANZA/DMM, MGStage, site-native official, JavBus, AVBase |
| maker/label/series | FANZA/DMM, MGStage, site-native official, JavBus |
| categories | FANZA/DMM, MGStage, site-native official, JavBus, Jav321 |
| actresses | local r18 mapping, official source, AVBase, JavBus, Jav321 |

The resolver should also output optional provenance for debugging:

```json
{
  "field_sources": {
    "title_ja": "fanza",
    "jacket_full_url": "mgstage",
    "runtime_mins": "fanza"
  }
}
```

This can be kept out of default JavHub views until needed.

## API Shape

Resolved movie responses should remain source-neutral:

- `content_id`
- `resolved_id`
- `canonical_number`
- `dvd_id`
- `title_en`
- `title_ja`
- `release_date`
- `runtime_mins`
- `maker_name`
- `label_name`
- `series_name`
- `categories`
- `actresses`
- `jacket_thumb_url`
- `jacket_full_url`
- `sample_images`
- `sample_url`
- `data_origin`
- `completeness_score`

JavHub must not know which source produced each field unless it opens a diagnostics view.

## Jobs

Add detail jobs separate from filmography jobs:

- `actress_filmography`: chicken job, expands catalog.
- `movie_detail`: egg job, enriches a single movie.
- `movie_detail_batch`: batch detail enrichment for low-completeness rows.
- `resolved_refresh`: recomputes materialized rows.

Scheduling policy:

- Newly created supplement-only movies are queued for detail enrichment.
- Matched r18 movies with missing key fields can be queued for detail enrichment.
- Failed provider requests use bounded retries and source-level cooldown.
- Each source can be enabled or disabled independently.

## JavHub Changes

Short term:

- Supplement movie list displays `dvd_id || canonical_number`.
- Supplement movie title falls back to `title || dvd_id || canonical_number`.

Medium term:

- Add supplement quality filters: missing cover, missing runtime, missing maker, missing categories, low completeness.
- Show field provenance in an admin diagnostics panel.
- Add actions for rerun detail, refresh resolved, and open source URL.

## Implementation Phases

1. Foundation fixes: DVD display formatter, supplement movie `dvd_id`, JavHub display fallback.
2. Provider registry and capability descriptors.
3. Detail provider interface and repository upsert path.
4. Field-value upsert and resolver policy.
5. First detail provider implementation, starting with AVBase detail or FANZA/DMM search/detail depending on access stability.
6. Batch detail jobs and supplement quality admin UX.
7. Additional sources by priority: FANZA/DMM, MGStage, JavBus, site-native uncensored sources, optional JavDB.

## Success Criteria

- Supplement-only rows display `SIVR-438` while matching still uses `SIVR438`.
- Adding a new source only requires provider implementation and registry entry, not JavHub-specific code.
- Detail fields can be traced to their source.
- JavHub receives one unified response shape across r18 and supplement data.
- A low-completeness supplement-only movie can be enriched into a cover/title/date/runtime/maker/category-complete resolved row.
