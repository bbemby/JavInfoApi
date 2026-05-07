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

type SupplementJob struct {
	ID                int64      `json:"id"`
	Source            string     `json:"source"`
	JobType           string     `json:"job_type"`
	LocalActressID    *int       `json:"local_actress_id,omitempty"`
	SourceActorID     *string    `json:"source_actor_id,omitempty"`
	SourceActorName   *string    `json:"source_actor_name,omitempty"`
	Status            string     `json:"status"`
	StartedAt         *time.Time `json:"started_at,omitempty"`
	FinishedAt        *time.Time `json:"finished_at,omitempty"`
	LastError         *string    `json:"last_error,omitempty"`
	TotalFound        int        `json:"total_found"`
	InsertedCount     int        `json:"inserted_count"`
	UpdatedCount      int        `json:"updated_count"`
	SupplementCreated int        `json:"supplement_created"`
	MatchedR18        int        `json:"matched_r18"`
	ResolvedRefreshed int        `json:"resolved_refreshed"`
	CreatedAt         time.Time  `json:"created_at"`
}

type SupplementJobQuery struct {
	Page           int
	PageSize       int
	Source         string
	Status         string
	LocalActressID int
}

type SupplementJobStartResult struct {
	JobID    int64  `json:"job_id"`
	Status   string `json:"status"`
	Existing bool   `json:"existing,omitempty"`
}

type SupplementJobActionResult struct {
	JobID  int64  `json:"job_id"`
	Status string `json:"status"`
}

type SupplementActressStatus struct {
	ActressID        int            `json:"actress_id"`
	Source           string         `json:"source"`
	LastJob          *SupplementJob `json:"last_job,omitempty"`
	SourceItems      int            `json:"source_items"`
	SupplementMovies int            `json:"supplement_movies"`
	MatchedR18       int            `json:"matched_r18"`
	SupplementOnly   int            `json:"supplement_only"`
	ResolvedVideos   int            `json:"resolved_videos"`
	LastFetchedAt    *time.Time     `json:"last_fetched_at,omitempty"`
}

type SupplementMovieSummary struct {
	ID               int64     `json:"id"`
	CanonicalNumber  *string   `json:"canonical_number,omitempty"`
	Title            *string   `json:"title,omitempty"`
	ReleaseDate      *string   `json:"release_date,omitempty"`
	MatchedContentID *string   `json:"matched_content_id,omitempty"`
	Status           string    `json:"status"`
	Confidence       float64   `json:"confidence"`
	Source           *string   `json:"source,omitempty"`
	SourceMovieID    *string   `json:"source_movie_id,omitempty"`
	SourceURL        *string   `json:"source_url,omitempty"`
	LocalActressID   *int      `json:"local_actress_id,omitempty"`
	ActressName      *string   `json:"actress_name,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type SupplementMovieQuery struct {
	Page           int
	PageSize       int
	Matched        *bool
	Source         string
	LocalActressID int
	Q              string
}

type SupplementStats struct {
	JobsByStatus         map[string]int `json:"jobs_by_status"`
	TotalSourceItems     int            `json:"total_source_items"`
	TotalMovies          int            `json:"total_movies"`
	MatchedR18           int            `json:"matched_r18"`
	SupplementOnly       int            `json:"supplement_only"`
	ResolvedVideos       int            `json:"resolved_videos"`
	ResolvedActressLinks int            `json:"resolved_actress_links"`
}
