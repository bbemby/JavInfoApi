package main

import (
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

func listSupplementSources(c *gin.Context) {
	c.JSON(http.StatusOK, supplementSourceCapabilities())
}

func listSupplementSourceHealth(c *gin.Context) {
	c.JSON(http.StatusOK, supplementSourceHealth.Statuses(DefaultSourceRegistry()))
}

func listSupplementSourceBudgets(c *gin.Context) {
	c.JSON(http.StatusOK, supplementSourceBudget.Statuses(DefaultSourceRegistry()))
}

func listSupplementProviderSmokeRuns(c *gin.Context) {
	limit := clampProviderSmokeRunListLimit(getQueryInt(c, "limit", 10))
	source := normalizeSourceName(c.Query("source"))
	if source != "" && (!supportsDetailJobSource(source) || isAllSource(source)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported detail source: " + source})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	runs, err := newSupplementRepository(pool).ListProviderSmokeRuns(ctx, limit, source)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, runs)
}

func runSupplementProviderSmoke(c *gin.Context) {
	var req ProviderSmokeRequest
	if !bindOptionalSupplementJSON(c, &req) {
		return
	}

	samples, err := providerSmokeSamplesFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	timeout := providerSmokeTimeout(req.TimeoutSeconds)

	ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
	defer cancel()

	reports := runProviderSmoke(ctx, samples)
	response := ProviderSmokeResponse{
		GeneratedAt: time.Now().UTC(),
		Total:       len(reports),
		Reports:     reports,
	}
	for _, report := range reports {
		if report.OK {
			response.OK++
		} else {
			response.Failed++
		}
	}
	if pool != nil {
		persistCtx, persistCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer persistCancel()
		repo := newSupplementRepository(pool)
		if _, err := repo.InsertProviderSmokeRun(persistCtx, req, response); err != nil {
			log.Printf("Failed to persist provider smoke run: %v", err)
		} else if pruned, err := repo.PruneProviderSmokeRuns(persistCtx, providerSmokeRunRetentionLimit); err != nil {
			log.Printf("Failed to prune provider smoke runs: %v", err)
		} else if pruned > 0 {
			log.Printf("Pruned %d provider smoke run(s)", pruned)
		}
	}
	c.JSON(http.StatusOK, response)
}

func providerSmokeTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = 90
	}
	if seconds < 5 {
		seconds = 5
	}
	if seconds > 180 {
		seconds = 180
	}
	return time.Duration(seconds) * time.Second
}

func providerSmokeSamplesFromRequest(req ProviderSmokeRequest) ([]ProviderSmokeSample, error) {
	if len(req.Samples) > 0 {
		if len(req.Samples) > 20 {
			return nil, errors.New("samples cannot exceed 20")
		}
		return normalizeProviderSmokeSamples(req.Samples)
	}
	source := normalizeSourceName(req.Source)
	sourceMovieID := strings.TrimSpace(req.SourceMovieID)
	if sourceMovieID != "" {
		return normalizeProviderSmokeSamples([]ProviderSmokeSample{{
			Name:          req.Name,
			Source:        source,
			SourceMovieID: sourceMovieID,
		}})
	}
	samples := defaultProviderSmokeSamples()
	if source == "" {
		return samples, nil
	}
	filtered := make([]ProviderSmokeSample, 0, len(samples))
	for _, sample := range samples {
		if normalizeSourceName(sample.Source) == source {
			filtered = append(filtered, sample)
		}
	}
	if len(filtered) == 0 {
		return nil, errors.New("no default smoke samples for source: " + source)
	}
	return filtered, nil
}

func normalizeProviderSmokeSamples(samples []ProviderSmokeSample) ([]ProviderSmokeSample, error) {
	normalized := make([]ProviderSmokeSample, 0, len(samples))
	for _, sample := range samples {
		sample.Source = normalizeSourceName(sample.Source)
		sample.SourceMovieID = strings.TrimSpace(sample.SourceMovieID)
		sample.Name = strings.TrimSpace(sample.Name)
		if sample.Source == "" {
			return nil, errors.New("sample source is required")
		}
		if sample.SourceMovieID == "" {
			return nil, errors.New("sample source_movie_id is required")
		}
		if !supportsDetailJobSource(sample.Source) || isAllSource(sample.Source) {
			return nil, errors.New("unsupported detail source: " + sample.Source)
		}
		if sample.Name == "" {
			sample.Name = sample.Source + " " + sample.SourceMovieID
		}
		normalized = append(normalized, sample)
	}
	if len(normalized) == 0 {
		return nil, errors.New("at least one smoke sample is required")
	}
	return normalized, nil
}

func pauseSupplementSource(c *gin.Context) {
	source := normalizeSourceName(c.Param("source"))
	var req SupplementSourcePauseRequest
	if !bindOptionalSupplementJSON(c, &req) {
		return
	}
	durationMinutes := req.DurationMinutes
	if durationMinutes <= 0 {
		durationMinutes = 24 * 60
	}
	if durationMinutes < 5 {
		durationMinutes = 5
	}
	if durationMinutes > 7*24*60 {
		durationMinutes = 7 * 24 * 60
	}
	status, err := supplementSourceHealth.Pause(source, req.Reason, time.Duration(durationMinutes)*time.Minute, DefaultSourceRegistry())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, SupplementSourceActionResult{Source: source, Status: status.RuntimeStatus, Health: status})
}

func resumeSupplementSource(c *gin.Context) {
	source := normalizeSourceName(c.Param("source"))
	status, err := supplementSourceHealth.Resume(source, DefaultSourceRegistry())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, SupplementSourceActionResult{Source: source, Status: status.RuntimeStatus, Health: status})
}

// checkSupplementSource live-probes a single source and folds the result into
// source health: a reachable source recovers to healthy (RecordSuccess clears
// failures + cooldown), a real outage degrades it (RecordFailure). It ignores
// the current cooldown on purpose — this is the manual "re-check & recover"
// button, so it must run even while the source is paused.
func checkSupplementSource(c *gin.Context) {
	source := normalizeSourceName(c.Param("source"))
	registry := DefaultSourceRegistry()
	// "all" fans out a bounded-concurrency probe across every known source — the
	// 全局检查 button. Same per-source semantics (recover/degrade), one request.
	if isAllSource(source) {
		checkAllSupplementSources(c, registry)
		return
	}
	if _, ok := registry.Get(source); !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported supplement source: " + source})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()

	start := time.Now()
	reachable, probeErr := probeSupplementSource(ctx, source)
	durationMS := time.Since(start).Milliseconds()

	if reachable {
		supplementSourceHealth.RecordSuccess(source)
	} else {
		supplementSourceHealth.RecordFailure(source, probeErr)
	}

	var health SupplementSourceHealth
	for _, s := range supplementSourceHealth.Statuses(registry) {
		if s.Source == source {
			health = s
			break
		}
	}
	result := gin.H{
		"source":      source,
		"status":      health.RuntimeStatus,
		"health":      health,
		"reachable":   reachable,
		"duration_ms": durationMS,
	}
	if probeErr != nil {
		result["error"] = probeErr.Error()
		result["error_type"] = classifySupplementSourceError(probeErr)
	}
	c.JSON(http.StatusOK, result)
}

// checkAllSupplementSourcesConcurrency bounds how many live probes run at once.
// Kept modest so the 1c2g box + the single FlareSolverr browser don't thrash
// when a handful of the probed sources need a Cloudflare solve.
const checkAllSupplementSourcesConcurrency = 5

// checkAllSupplementSources probes every known source with bounded concurrency,
// folding each result into source health exactly like the per-source check, and
// returns an aggregate. Backs the 全局检查 button (POST .../sources/all/check).
func checkAllSupplementSources(c *gin.Context, registry SourceRegistry) {
	sources := allKnownSupplementSources()

	ctx, cancel := context.WithTimeout(c.Request.Context(), 4*time.Minute)
	defer cancel()

	type sourceProbe struct {
		Source     string `json:"source"`
		Status     string `json:"status"`
		Reachable  bool   `json:"reachable"`
		DurationMS int64  `json:"duration_ms"`
		ErrorType  string `json:"error_type,omitempty"`
		Error      string `json:"error,omitempty"`
	}

	results := make([]sourceProbe, len(sources))
	sem := make(chan struct{}, checkAllSupplementSourcesConcurrency)
	var wg sync.WaitGroup
	for i, source := range sources {
		wg.Add(1)
		go func(i int, source string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			probeCtx, probeCancel := context.WithTimeout(ctx, 45*time.Second)
			defer probeCancel()

			start := time.Now()
			reachable, probeErr := probeSupplementSource(probeCtx, source)
			durationMS := time.Since(start).Milliseconds()
			if reachable {
				supplementSourceHealth.RecordSuccess(source)
			} else {
				supplementSourceHealth.RecordFailure(source, probeErr)
			}
			res := sourceProbe{Source: source, Reachable: reachable, DurationMS: durationMS}
			if probeErr != nil {
				res.Error = probeErr.Error()
				res.ErrorType = classifySupplementSourceError(probeErr)
			}
			results[i] = res
		}(i, source)
	}
	wg.Wait()

	statusBySource := make(map[string]string)
	for _, s := range supplementSourceHealth.Statuses(registry) {
		statusBySource[s.Source] = s.RuntimeStatus
	}
	reachableCount := 0
	for i := range results {
		results[i].Status = statusBySource[results[i].Source]
		if results[i].Reachable {
			reachableCount++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"source":      allSourceName,
		"checked":     len(results),
		"reachable":   reachableCount,
		"unreachable": len(results) - reachableCount,
		"results":     results,
	})
}

// probeSupplementSource issues one lightweight, representative request against a
// source. It returns reachable=true when the source answered (even with no
// match — a "no candidate" miss still proves the site is up and not CF-blocked);
// reachable=false only for genuine outages (cloudflare/timeout/network/http).
func probeSupplementSource(ctx context.Context, source string) (bool, error) {
	const probeKeyword = "SSIS-001"
	const probeTalent = "三上悠亜"

	var err error
	switch {
	case source == avbaseSourceName:
		if provider, ok := newFilmographyProvider(source); ok {
			_, err = provider.GetAllTalentFilmography(ctx, probeTalent)
		} else {
			return false, errors.New("no probe provider for source: " + source)
		}
	default:
		if provider, ok := newSearchProvider(source); ok {
			_, err = provider.SearchMovie(ctx, probeKeyword)
		} else if provider, ok := newDetailProvider(source); ok {
			_, err = provider.FetchMovieDetail(ctx, probeKeyword)
		} else {
			return false, errors.New("no probe provider for source: " + source)
		}
	}

	if err == nil {
		return true, nil
	}
	// Only genuine "the site is down/blocked" errors mark a source unreachable.
	// Everything else (no_candidate, a probe number that doesn't fit this
	// source's ID format, parser quirks) means the provider is functioning — the
	// generic SSIS-001 probe simply isn't carried by e.g. an uncensored maker.
	switch classifySupplementSourceError(err) {
	case "network", "timeout", "cloudflare", "http_status", "budget_wait":
		return false, err
	default:
		return true, nil
	}
}
