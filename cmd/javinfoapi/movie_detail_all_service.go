package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

const autoDetailCandidateConfidence = 0.90
const defaultMovieDetailAllProviderTimeout = 20 * time.Second

type MovieDetailAllService struct {
	store           MovieDetailStore
	detailProviders map[string]DetailProvider
	searchProviders map[string]SearchProvider
	sourceOrder     []string
	providerTimeout time.Duration
}

type movieDetailTask struct {
	source string
	run    func(context.Context) (*MovieDetailResult, error)
}

type movieDetailTaskResult struct {
	source string
	result *MovieDetailResult
	err    error
}

type partialMovieDetailRetryError struct {
	message string
}

func (e *partialMovieDetailRetryError) Error() string {
	return e.message
}

func NewDefaultMovieDetailAllService(store MovieDetailStore) *MovieDetailAllService {
	detailProviders := make([]DetailProvider, 0, len(allDetailProviderSources()))
	for _, source := range allDetailProviderSources() {
		if provider, ok := newDetailProvider(source); ok {
			detailProviders = append(detailProviders, provider)
		}
	}

	searchProviders := make([]SearchProvider, 0, len(allSearchProviderSources()))
	for _, source := range allSearchProviderSources() {
		if provider, ok := newSearchProvider(source); ok {
			searchProviders = append(searchProviders, provider)
		}
	}

	return NewMovieDetailAllService(store, detailProviders, searchProviders)
}

func NewMovieDetailAllService(store MovieDetailStore, detailProviders []DetailProvider, searchProviders []SearchProvider) *MovieDetailAllService {
	service := &MovieDetailAllService{
		store:           store,
		detailProviders: map[string]DetailProvider{},
		searchProviders: map[string]SearchProvider{},
		sourceOrder:     []string{},
		providerTimeout: defaultMovieDetailAllProviderTimeout,
	}
	for _, provider := range detailProviders {
		if provider == nil {
			continue
		}
		source := normalizeSourceName(provider.Source())
		if source == "" {
			continue
		}
		service.detailProviders[source] = provider
	}
	for _, provider := range searchProviders {
		if provider == nil {
			continue
		}
		source := normalizeSourceName(provider.Source())
		if source == "" {
			continue
		}
		service.searchProviders[source] = provider
	}

	seen := map[string]struct{}{}
	for _, source := range allDetailProviderSources() {
		source = normalizeSourceName(source)
		if _, ok := service.detailProviders[source]; !ok {
			continue
		}
		service.sourceOrder = append(service.sourceOrder, source)
		seen[source] = struct{}{}
	}
	for source := range service.detailProviders {
		if _, ok := seen[source]; ok {
			continue
		}
		service.sourceOrder = append(service.sourceOrder, source)
	}
	return service
}

func (s *MovieDetailAllService) EnrichMovie(ctx context.Context, sourceMovieID string) (*MovieDetailResult, error) {
	sourceMovieID = strings.TrimSpace(sourceMovieID)
	if sourceMovieID == "" {
		return nil, fmt.Errorf("source_movie_id is required")
	}

	tasks := s.movieDetailTasks(sourceMovieID)
	if len(tasks) == 0 {
		return nil, fmt.Errorf("no detail providers are available for source=all")
	}

	results := make(chan movieDetailTaskResult, len(tasks))
	for _, task := range tasks {
		task := task
		go func() {
			taskCtx := ctx
			cancel := func() {}
			if s.providerTimeout > 0 {
				taskCtx, cancel = context.WithTimeout(ctx, s.providerTimeout)
			}
			defer cancel()
			result, err := task.run(taskCtx)
			results <- movieDetailTaskResult{source: task.source, result: result, err: err}
		}()
	}

	summary := &MovieDetailResult{
		Source:         allSourceName,
		SourceMovieID:  sourceMovieID,
		Details:        []MovieDetailProviderResult{},
		ProviderStatus: map[string]string{},
	}
	for _, source := range allDetailProviderSources() {
		if _, ok := s.detailProviders[source]; ok {
			continue
		}
		summary.ProviderStatus[source] = "unavailable"
	}
	errorsBySource := map[string]string{}
	hasRetryableError := false
	for range tasks {
		taskResult := <-results
		if taskResult.err != nil {
			if isCoolingDownSourceError(taskResult.err) {
				summary.ProviderStatus[taskResult.source] = "cooling_down"
				hasRetryableError = true
			} else if isContextCancellationError(taskResult.err) {
				summary.ProviderStatus[taskResult.source] = "canceled"
			} else if isSourceBudgetWaitError(taskResult.err) {
				summary.ProviderStatus[taskResult.source] = "deferred"
				hasRetryableError = true
			} else {
				if shouldRecordSupplementSourceFailure(taskResult.err) {
					supplementSourceHealth.RecordFailure(taskResult.source, taskResult.err)
				}
				summary.ProviderStatus[taskResult.source] = "failed"
				if isRetryableSupplementJobError(taskResult.err) {
					hasRetryableError = true
				}
			}
			errorsBySource[taskResult.source] = taskResult.err.Error()
			continue
		}
		if taskResult.result == nil {
			// A nil detail with no error is a content miss (the source answered but
			// carries no match for this number), not an outage — don't degrade health.
			errorsBySource[taskResult.source] = "empty detail result"
			summary.ProviderStatus[taskResult.source] = "failed"
			continue
		}
		supplementSourceHealth.RecordSuccess(taskResult.source)
		summary.ProviderStatus[taskResult.source] = "succeeded"
		summary.Details = append(summary.Details, MovieDetailProviderResult{
			Source:            taskResult.result.Source,
			SourceMovieID:     taskResult.result.SourceMovieID,
			SupplementMovieID: taskResult.result.SupplementMovieID,
			ResolvedRefreshed: taskResult.result.ResolvedRefreshed,
		})
		summary.ResolvedRefreshed += taskResult.result.ResolvedRefreshed
		if summary.SupplementMovieID == 0 {
			summary.SupplementMovieID = taskResult.result.SupplementMovieID
		}
	}
	sort.SliceStable(summary.Details, func(i, j int) bool {
		return s.sourceRank(summary.Details[i].Source) < s.sourceRank(summary.Details[j].Source)
	})
	summary.TotalFound = len(summary.Details)
	if len(errorsBySource) > 0 {
		summary.Errors = errorsBySource
	}
	// If at least one provider enriched the movie, the job succeeded. Remaining
	// per-source failures (cooling down, cloudflare-gated, no candidate) are kept
	// in ProviderStatus/Errors and surfaced as a warning by
	// movieDetailResultWarning — they must NOT fail the whole job and retry it,
	// or permanently-broken sources (javlibrary cloudflare, mgstage 403) would
	// drive every detail job into the retry/failure storm.
	if len(summary.Details) > 0 {
		return summary, nil
	}
	// Nothing succeeded.
	if allErrorsAreContextCancellation(errorsBySource) {
		return summary, context.Canceled
	}
	if hasRetryableError {
		return summary, &partialMovieDetailRetryError{message: "partial retryable detail failures: " + formatSourceErrors(errorsBySource)}
	}
	return summary, fmt.Errorf("all detail sources failed: %s", formatSourceErrors(errorsBySource))
}

func (s *MovieDetailAllService) movieDetailTasks(sourceMovieID string) []movieDetailTask {
	tasks := make([]movieDetailTask, 0, len(s.sourceOrder))
	for _, source := range s.sourceOrder {
		detailProvider := s.detailProviders[source]
		if detailProvider == nil {
			continue
		}
		// Number-family routing: don't query a maker site that can't carry this
		// number (e.g. a censored DMM number against an uncensored maker). Cuts
		// wasted requests + ban risk when fanning out across many sources.
		if !sourceAppliesToNumber(source, sourceMovieID) {
			continue
		}
		if supplementSourceHealth.IsCoolingDown(source) {
			tasks = append(tasks, movieDetailTask{
				source: source,
				run: func(context.Context) (*MovieDetailResult, error) {
					return nil, coolingDownSourceError(source)
				},
			})
			continue
		}
		if searchProvider := s.searchProviders[source]; searchProvider != nil {
			tasks = append(tasks, movieDetailTask{
				source: source,
				run: func(ctx context.Context) (*MovieDetailResult, error) {
					return s.enrichMovieFromSearchCandidate(ctx, searchProvider, detailProvider, sourceMovieID)
				},
			})
			continue
		}
		tasks = append(tasks, movieDetailTask{
			source: source,
			run: func(ctx context.Context) (*MovieDetailResult, error) {
				return NewMovieDetailService(detailProvider, s.store).EnrichMovie(ctx, sourceMovieID)
			},
		})
	}
	return tasks
}

func allErrorsAreContextCancellation(errorsBySource map[string]string) bool {
	if len(errorsBySource) == 0 {
		return false
	}
	for _, message := range errorsBySource {
		if !strings.Contains(strings.ToLower(message), context.Canceled.Error()) {
			return false
		}
	}
	return true
}

func (s *MovieDetailAllService) enrichMovieFromSearchCandidate(ctx context.Context, searchProvider SearchProvider, detailProvider DetailProvider, sourceMovieID string) (*MovieDetailResult, error) {
	keyword := movieDetailSearchKeyword(sourceMovieID)
	candidates, err := searchProvider.SearchMovie(ctx, keyword)
	if err != nil {
		return nil, err
	}
	candidate, ok := selectMovieDetailSearchCandidate(keyword, candidates)
	if !ok {
		return nil, fmt.Errorf("no high-confidence %s candidate for %s", searchProvider.Source(), keyword)
	}
	return NewMovieDetailService(detailProvider, s.store).EnrichMovie(ctx, candidate.SourceMovieID)
}

func (s *MovieDetailAllService) sourceRank(source string) int {
	source = normalizeSourceName(source)
	for i, orderedSource := range s.sourceOrder {
		if source == orderedSource {
			return i
		}
	}
	return len(s.sourceOrder)
}

func movieDetailSearchKeyword(sourceMovieID string) string {
	display := displayDVDID(sourceMovieID)
	if strings.HasPrefix(display, "FC2-PPV-") {
		return display
	}
	parsed := fanzaParseNumber(sourceMovieID)
	if parsedNormalized := normalizeMovieNumber(parsed); parsedNormalized != "" && parsedNormalized != normalizeMovieNumber(sourceMovieID) {
		return parsed
	}
	return display
}

func selectMovieDetailSearchCandidate(keyword string, candidates []MovieSearchCandidate) (MovieSearchCandidate, bool) {
	target := normalizeMovieNumber(keyword)
	if target == "" {
		return MovieSearchCandidate{}, false
	}

	var best MovieSearchCandidate
	bestConfidence := -1.0
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.SourceMovieID) == "" {
			continue
		}
		normalizedNumber := candidate.NormalizedNumber
		if normalizedNumber == "" {
			normalizedNumber = normalizeMovieNumber(firstNonEmpty(candidate.RawNumber, candidate.DisplayNumber, candidate.SourceMovieID))
		}
		if normalizedNumber != target {
			continue
		}
		confidence := candidate.Confidence
		if confidence == 0 {
			confidence = autoDetailCandidateConfidence
		}
		if confidence < autoDetailCandidateConfidence || confidence < bestConfidence {
			continue
		}
		best = candidate
		bestConfidence = confidence
	}
	if bestConfidence < 0 {
		return MovieSearchCandidate{}, false
	}
	return best, true
}

func formatSourceErrors(errorsBySource map[string]string) string {
	if len(errorsBySource) == 0 {
		return "no detail results"
	}
	sources := make([]string, 0, len(errorsBySource))
	for source := range errorsBySource {
		sources = append(sources, source)
	}
	sort.Strings(sources)
	parts := make([]string, 0, len(sources))
	for _, source := range sources {
		parts = append(parts, source+": "+errorsBySource[source])
	}
	return strings.Join(parts, "; ")
}

func movieDetailResultWarning(result *MovieDetailResult) *string {
	if result == nil || len(result.Errors) == 0 {
		return nil
	}
	failedSources := make([]string, 0, len(result.Errors))
	for source := range result.Errors {
		if result.ProviderStatus != nil && result.ProviderStatus[source] != "failed" {
			continue
		}
		failedSources = append(failedSources, source)
	}
	if len(failedSources) == 0 {
		return nil
	}
	sort.Strings(failedSources)
	parts := make([]string, 0, len(failedSources))
	for _, source := range failedSources {
		parts = append(parts, source+"="+result.Errors[source])
	}
	warning := "partial failures: " + strings.Join(parts, "; ")
	return &warning
}
