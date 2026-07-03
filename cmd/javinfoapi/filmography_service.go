package main

import (
	"context"
	"errors"
	"strings"
	"sync"
)

var ErrActressNameMissing = errors.New("actress has no usable name")

// filmographyResolveConcurrency bounds how many of an actress's works upsert +
// resolve at once. Each runs in its own short transaction (ON CONFLICT
// serializes any same-canonical variant race), so a prolific actress's 1000+
// works no longer drain strictly one-at-a-time. Kept well under the DB pool
// (DB_MAX_CONN, default 20) so concurrent requests still get connections.
const filmographyResolveConcurrency = 6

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

	var (
		mu       sync.Mutex
		firstErr error
	)
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	fail := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
			cancel() // stop launching/processing the rest
		}
		mu.Unlock()
	}
	sem := make(chan struct{}, filmographyResolveConcurrency)
	var wg sync.WaitGroup
	for _, item := range items {
		item := item
		item.Source = s.provider.Source()
		item.LocalActressID = actressID
		if item.SourceActorName == "" {
			item.SourceActorName = actressName
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-wctx.Done():
				return
			}

			inserted, err := s.store.UpsertSourceFilmographyItem(wctx, item)
			if err != nil {
				fail(err)
				return
			}
			mu.Lock()
			if inserted {
				result.SourceInserted++
			} else {
				result.SourceUpdated++
			}
			mu.Unlock()

			if !merge {
				mu.Lock()
				result.UnverifiedItems++
				mu.Unlock()
				return
			}

			outcome, err := s.store.ResolveFilmographyItem(wctx, item)
			if err != nil {
				fail(err)
				return
			}
			mu.Lock()
			if outcome.CreatedSupplement {
				result.SupplementCreated++
			}
			if outcome.MatchedContentID != "" {
				result.MatchedR18++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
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
