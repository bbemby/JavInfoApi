package main

import (
	"context"
	"encoding/json"
	"time"
)

type FilmographyItem struct {
	Source           string
	SourceActorID    string
	SourceActorName  string
	LocalActressID   int
	SourceMovieID    string
	SourceURL        string
	RawNumber        string
	NormalizedNumber string
	Title            string
	ReleaseDate      *time.Time
	ActorNames       []string
	RawData          json.RawMessage
}

type ResolveOutcome struct {
	SupplementMovieID int64
	CreatedSupplement bool
	MatchedContentID  string
}

type SupplementFilmographyResult struct {
	ActressID         int    `json:"actress_id"`
	ActressName       string `json:"actress_name"`
	Source            string `json:"source"`
	TotalFound        int    `json:"total_found"`
	SourceInserted    int    `json:"source_inserted"`
	SourceUpdated     int    `json:"source_updated"`
	SupplementCreated int    `json:"supplement_created"`
	MatchedR18        int    `json:"matched_r18"`
	ResolvedRefreshed int    `json:"resolved_refreshed"`
}

type FilmographyProvider interface {
	Source() string
	GetAllTalentFilmography(ctx context.Context, name string) ([]FilmographyItem, error)
}

type FilmographyStore interface {
	GetActress(ctx context.Context, id int) (Actress, error)
	UpsertSourceFilmographyItem(ctx context.Context, item FilmographyItem) (bool, error)
	ResolveFilmographyItem(ctx context.Context, item FilmographyItem) (ResolveOutcome, error)
	RefreshResolvedActress(ctx context.Context, actressID int) (int, error)
}

type ResolvedActressVideoQuery struct {
	ActressID   int
	Page        int
	PageSize    int
	ServiceCode string
	Year        int
	SortBy      string
}
