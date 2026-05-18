package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const minMovieDetailWriteQualityScore = 3

type MovieDetailService struct {
	provider DetailProvider
	store    MovieDetailStore
}

func NewMovieDetailService(provider DetailProvider, store MovieDetailStore) *MovieDetailService {
	return &MovieDetailService{provider: provider, store: store}
}

func (s *MovieDetailService) EnrichMovie(ctx context.Context, sourceMovieID string) (*MovieDetailResult, error) {
	release, err := supplementSourceBudget.Acquire(ctx, s.provider.Source())
	if err != nil {
		return nil, err
	}
	defer release()

	detail, err := s.provider.FetchMovieDetail(ctx, sourceMovieID)
	if err != nil {
		return nil, err
	}
	detail.Source = s.provider.Source()
	detail.Summary = cleanPlainSummaryText(detail.Summary)
	if detail.SourceMovieID == "" {
		detail.SourceMovieID = sourceMovieID
	}
	if detail.NormalizedNumber == "" {
		detail.NormalizedNumber = normalizeMovieNumber(firstNonEmpty(detail.RawNumber, detail.DisplayNumber, detail.SourceMovieID))
	}
	if detail.DisplayNumber == "" {
		detail.DisplayNumber = displayDVDID(firstNonEmpty(detail.RawNumber, detail.NormalizedNumber, detail.SourceMovieID))
	}
	if detail.FetchedAt.IsZero() {
		detail.FetchedAt = time.Now().UTC()
	}
	if err := validateMovieDetailForWrite(detail); err != nil {
		return nil, err
	}

	if err := s.store.UpsertSourceMovieDetail(ctx, detail); err != nil {
		return nil, err
	}
	supplementMovieID, err := s.store.FindSupplementMovieForDetail(ctx, detail)
	if err != nil {
		return nil, err
	}
	if err := s.store.UpsertSupplementMovieFieldValues(ctx, supplementMovieID, detail); err != nil {
		return nil, err
	}
	refreshed, err := s.store.RefreshResolvedMovie(ctx, supplementMovieID)
	if err != nil {
		return nil, err
	}

	return &MovieDetailResult{
		Source:            detail.Source,
		SourceMovieID:     detail.SourceMovieID,
		SupplementMovieID: supplementMovieID,
		ResolvedRefreshed: refreshed,
	}, nil
}

func validateMovieDetailForWrite(detail MovieDetail) error {
	quality := scoreMovieDetail(detail)
	if len(quality.Warnings) > 0 {
		return fmt.Errorf("low quality detail from %s:%s: %s", detail.Source, detail.SourceMovieID, strings.Join(quality.Warnings, ","))
	}
	if quality.Score < minMovieDetailWriteQualityScore {
		return fmt.Errorf("low quality detail from %s:%s: score %d/%d", detail.Source, detail.SourceMovieID, quality.Score, quality.MaxScore)
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
