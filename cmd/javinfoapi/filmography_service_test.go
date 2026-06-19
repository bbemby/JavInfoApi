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
	anchorNumbers []string
}

func (s *fakeFilmographyStore) GetActressFilmographyNumbers(ctx context.Context, actressID int, source string) ([]string, error) {
	return s.anchorNumbers, nil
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

func TestSupplementActressFilmographyMergesVerifiedNonAnchorSource(t *testing.T) {
	// javbus works overlap the avbase anchor heavily → verified → merged.
	provider := &fakeFilmographyProvider{
		source: "javbus",
		items: []FilmographyItem{
			{Source: "javbus", SourceMovieID: "AAA-001", NormalizedNumber: "AAA001"},
			{Source: "javbus", SourceMovieID: "BBB-002", NormalizedNumber: "BBB002"},
			{Source: "javbus", SourceMovieID: "CCC-003", NormalizedNumber: "CCC003"},
			{Source: "javbus", SourceMovieID: "DDD-004", NormalizedNumber: "DDD004"},
		},
	}
	store := &fakeFilmographyStore{
		actress:       Actress{ID: 20, NameKanji: strPtr("テスト")},
		anchorNumbers: []string{"AAA001", "BBB002", "CCC003", "ZZZ999"},
		refreshCount:  4,
	}
	service := NewFilmographyService(provider, store)

	got, err := service.SupplementActressFilmography(context.Background(), 20)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if !got.IdentityVerified || got.IdentityShared != 3 {
		t.Fatalf("expected verified with 3 shared, got %+v", got)
	}
	if len(store.resolvedItems) != 4 || got.UnverifiedItems != 0 {
		t.Fatalf("verified source must merge all items; resolved=%d result=%+v", len(store.resolvedItems), got)
	}
}

func TestSupplementActressFilmographySkipsUnverifiedNonAnchorSource(t *testing.T) {
	// javbus works barely overlap the anchor (homonym actress) → not verified →
	// stored for provenance but never resolved into supplement_movies.
	provider := &fakeFilmographyProvider{
		source: "javbus",
		items: []FilmographyItem{
			{Source: "javbus", SourceMovieID: "XXX-100", NormalizedNumber: "XXX100"},
			{Source: "javbus", SourceMovieID: "YYY-200", NormalizedNumber: "YYY200"},
			{Source: "javbus", SourceMovieID: "ZZZ-300", NormalizedNumber: "ZZZ300"},
		},
	}
	store := &fakeFilmographyStore{
		actress:       Actress{ID: 21, NameKanji: strPtr("同名")},
		anchorNumbers: []string{"AAA001", "BBB002", "CCC003", "DDD004"},
		refreshCount:  9,
	}
	service := NewFilmographyService(provider, store)

	got, err := service.SupplementActressFilmography(context.Background(), 21)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if got.IdentityVerified {
		t.Fatalf("expected unverified, got %+v", got)
	}
	if len(store.storedItems) != 3 {
		t.Fatalf("unverified items must still be stored for provenance, got %d", len(store.storedItems))
	}
	if len(store.resolvedItems) != 0 || got.UnverifiedItems != 3 || got.ResolvedRefreshed != 0 {
		t.Fatalf("unverified source must not merge; resolved=%d result=%+v", len(store.resolvedItems), got)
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
