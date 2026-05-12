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
		actress:      Actress{ID: 10, NameRomaji: strPtr("Ruka Itoi"), NameKanji: strPtr("糸井瑠花")},
		inserted:     []bool{true},
		outcomes:     []ResolveOutcome{{CreatedSupplement: true}},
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
		actress:      Actress{ID: 11, NameKana: strPtr("かな名")},
		inserted:     []bool{true, false},
		outcomes:     []ResolveOutcome{{MatchedContentID: "aaa001"}, {CreatedSupplement: true}},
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
