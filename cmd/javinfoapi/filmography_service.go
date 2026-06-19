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
		ActressID:        actressID,
		ActressName:      actressName,
		Source:           s.provider.Source(),
		TotalFound:       len(items),
		IdentityVerified: true, // anchor source is verified by definition
	}

	// Cross-source identity alignment: a non-anchor 鸡源 is only merged when its
	// works overlap the anchor (AVBase) set enough. Otherwise we keep the raw
	// rows for provenance but do not resolve them into supplement_movies.
	merge := true
	if !isAnchorFilmographySource(s.provider.Source()) {
		anchorNumbers, err := s.store.GetActressFilmographyNumbers(ctx, actressID, anchorFilmographySource)
		if err != nil {
			return nil, err
		}
		candidate := numberSet(collectFilmographyNumbers(items))
		shared, ratio := filmographyNumberOverlap(numberSet(anchorNumbers), candidate)
		verified := filmographyIdentityVerified(len(anchorNumbers), shared, ratio)
		result.IdentityVerified = verified
		result.IdentityShared = shared
		result.IdentityRatio = ratio
		merge = verified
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

		if !merge {
			result.UnverifiedItems++
			continue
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

	if !merge {
		// Nothing merged — no resolved layer to refresh.
		return result, nil
	}

	refreshed, err := s.store.RefreshResolvedActress(ctx, actressID)
	if err != nil {
		return nil, err
	}
	result.ResolvedRefreshed = refreshed

	return result, nil
}

func collectFilmographyNumbers(items []FilmographyItem) []string {
	numbers := make([]string, 0, len(items))
	for _, item := range items {
		numbers = append(numbers, item.NormalizedNumber)
	}
	return numbers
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
