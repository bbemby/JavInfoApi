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
