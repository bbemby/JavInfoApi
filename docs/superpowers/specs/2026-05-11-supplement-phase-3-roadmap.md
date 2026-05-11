# Supplement Phase 3 Roadmap

## Goals

Phase 3 turns the multi-source supplement MVP into an operator-friendly, actor-first completion workflow:

- keep AVBase as the primary filmography source;
- use all available providers as field/detail sources;
- avoid batch detail jobs failing just because local concurrency is full;
- expose source runtime health for diagnostics;
- provide manual match/ignore/unmatch operations for cases where automatic number matching is ambiguous.

## Implemented In This Pass

### Queue behavior

`source_fetch_jobs` still stores queued/running/succeeded/failed jobs. HTTP handlers only enqueue jobs; background workers claim queued jobs with `FOR UPDATE SKIP LOCKED` and then execute them.

This preserves the existing API contract while making batch detail completion behave like a real queue from the user's point of view. It also avoids duplicate claims when multiple JavInfoApi processes are running.

Queued jobs now have `next_run_at` and `attempt_count`. Temporary source errors are requeued with backoff up to three real attempts, while jobs delayed only because a source is paused or cooling down keep their attempt budget.

Detail fetching uses a two-level per-source budget. A concrete provider such as FANZA or JavBus only runs one detail request at a time inside a JavInfoApi process, including requests spawned by `source=all`; when PostgreSQL is configured, the same budget is also guarded by a source-specific advisory lock so multiple JavInfoApi processes share the limit.

Workers no longer poll future retries on a fixed 5-second loop. When no queued job is ready, they read the earliest `next_run_at` and sleep until that time, while new job creation still wakes them immediately.

### Source health

JavInfoApi now tracks process-local health per detail source:

- success/failure counts;
- consecutive failures;
- last success/failure timestamps;
- classified last error type;
- cooldown until timestamp after repeated failures.

`source=all` skips cooling-down sources. Direct single-source calls surface the cooldown as an error.

The health snapshot is persisted in `supplement_source_health`, so service restarts retain source counts, recent error type, and cooldown state.

Operators can also pause and resume a source manually:

- `POST /api/v1/supplement/sources/{source}/pause`
- `POST /api/v1/supplement/sources/{source}/resume`

Manual pause is surfaced as `runtime_status=paused` and uses the same source-health gate as automatic cooldown.

### Manual correction

New manual correction endpoints:

- `POST /api/v1/supplement/movies/{id}/match`
- `POST /api/v1/supplement/movies/{id}/ignore`
- `POST /api/v1/supplement/movies/{id}/unmatch`

Manual match writes `matched_content_id`, marks the matching candidate as `manual_matched`, rejects other candidates, and refreshes related actor resolved output.

Manual ignore marks the supplement movie as `manual_ignored` so it is not inserted as supplement-only resolved output.

Manual operations are now recorded in `supplement_movie_manual_actions` and surfaced from movie source diagnostics, so operators can see recent match/ignore/unmatch history.

### JavHub management support

JavHub proxies the new endpoints and adds management UI controls in the supplement diagnostics sheet and source health cards. The normal actor/movie experience remains source-neutral.

### FC2 provider foundation

FC2 is now registered as an independent search/detail source. It keeps FC2 identity separate from ordinary DVD IDs: provider-native `source_movie_id` is the FC2 numeric article ID, while display and canonical numbers remain `FC2-PPV-1234567` / `FC2PPV1234567`. This gives `source=all` a FC2-aware field source without forcing FC2 into censored DVD matching rules.

The FC2 parser has been smoke-tested against the real site through the configured proxy. The live samples `FC2-PPV-4897640` and `FC2-PPV-4899130` parse real titles, cover/thumb URLs, runtime, seller, tags, and sample images while rejecting default FC2 market titles and logo/noimage assets.

### Provider smoke diagnostics

`TestProviderSmokeFromEnv` can run live provider smoke checks without writing database records. Set `JAVINFO_PROVIDER_SMOKE=1` and, when needed, `JAVINFO_SOURCE_PROXY_URL=http://127.0.0.1:1082` to validate FANZA, Jav321, and FC2 samples against current live HTML.

## Remaining Work

1. Add additional site-native providers after their number-profile fixtures are locked.
2. Promote the live provider smoke runner into a regular quality gate or diagnostic endpoint if operators need one-click provider regression checks.
3. Add operator identity to manual correction audit entries if auth/user accounts become available.
4. Add source-budget observability if operators need to inspect active waits/locks from the management UI.
