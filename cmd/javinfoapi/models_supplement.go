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

type MovieDetail struct {
	Source           string
	SourceMovieID    string
	SourceURL        string
	RawNumber        string
	NormalizedNumber string
	DisplayNumber    string
	Title            string
	ReleaseDate      *time.Time
	RuntimeMins      *int
	MakerName        string
	LabelName        string
	SeriesName       string
	CategoryNames    []string
	ActorNames       []string
	Summary          string
	Score            *float64
	CoverURL         string
	CoverThumbURL    string
	SampleImageURLs  []string
	SampleMovieURL   string
	RawData          json.RawMessage
	FetchedAt        time.Time
}

type MovieSearchCandidate struct {
	Source           string
	SourceMovieID    string
	SourceURL        string
	RawNumber        string
	NormalizedNumber string
	DisplayNumber    string
	Title            string
	ReleaseDate      *time.Time
	CoverURL         string
	Confidence       float64
	RawData          json.RawMessage
}

type ProviderCapability struct {
	Source              string
	SupportsFilmography bool
	SupportsSearch      bool
	SupportsDetail      bool
	FieldPriority       int
}

type SupplementSourceCapability struct {
	Source               string         `json:"source"`
	DisplayName          string         `json:"display_name"`
	SupportsFilmography  bool           `json:"supports_filmography"`
	SupportsSearch       bool           `json:"supports_search"`
	SupportsDetail       bool           `json:"supports_detail"`
	SupportsActorResolve bool           `json:"supports_actor_resolve"`
	RuntimeFilmography   bool           `json:"runtime_filmography"`
	RuntimeSearch        bool           `json:"runtime_search"`
	RuntimeDetail        bool           `json:"runtime_detail"`
	FieldPriority        map[string]int `json:"field_priority,omitempty"`
}

type SupplementSourceBudgetStatus struct {
	Source            string `json:"source"`
	DisplayName       string `json:"display_name"`
	LocalActive       int    `json:"local_active"`
	LocalLimit        int    `json:"local_limit"`
	GlobalLockEnabled bool   `json:"global_lock_enabled"`
}

type ProviderSmokeRunSummary struct {
	ID          int64                 `json:"id"`
	GeneratedAt time.Time             `json:"generated_at"`
	Total       int                   `json:"total"`
	OK          int                   `json:"ok"`
	Failed      int                   `json:"failed"`
	Request     ProviderSmokeRequest  `json:"request"`
	Response    ProviderSmokeResponse `json:"response"`
	CreatedAt   time.Time             `json:"created_at"`
}

type ResolveOutcome struct {
	SupplementMovieID int64
	CreatedSupplement bool
	MatchedContentID  string
}

type MovieDetailResult struct {
	Source            string                      `json:"source"`
	SourceMovieID     string                      `json:"source_movie_id"`
	SupplementMovieID int64                       `json:"supplement_movie_id"`
	ResolvedRefreshed int                         `json:"resolved_refreshed"`
	TotalFound        int                         `json:"total_found,omitempty"`
	Details           []MovieDetailProviderResult `json:"details,omitempty"`
	Errors            map[string]string           `json:"errors,omitempty"`
	ProviderStatus    map[string]string           `json:"provider_status,omitempty"`
}

type MovieDetailProviderResult struct {
	Source            string `json:"source"`
	SourceMovieID     string `json:"source_movie_id"`
	SupplementMovieID int64  `json:"supplement_movie_id"`
	ResolvedRefreshed int    `json:"resolved_refreshed"`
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
	// Identity alignment (non-anchor 鸡源 only).
	IdentityVerified bool    `json:"identity_verified"`
	IdentityShared   int     `json:"identity_shared"`
	IdentityRatio    float64 `json:"identity_ratio"`
	UnverifiedItems  int     `json:"unverified_items,omitempty"`
}

type SupplementSourceCoverage struct {
	Source string `json:"source"`
	Count  int    `json:"count"`
}

// SupplementActressCoverage answers "how much more complete is the merged
// catalog than AVBase alone?" for one actress, computed on demand.
type SupplementActressCoverage struct {
	ActressID        int                        `json:"actress_id"`
	AnchorSource     string                     `json:"anchor_source"`
	AnchorCount      int                        `json:"anchor_count"`
	UnionReported    int                        `json:"union_reported"`
	CatalogCount     int                        `json:"catalog_count"`
	NetNewOverAnchor int                        `json:"net_new_over_anchor"`
	PerSource        []SupplementSourceCoverage `json:"per_source"`
}

type FilmographyProvider interface {
	Source() string
	GetAllTalentFilmography(ctx context.Context, name string) ([]FilmographyItem, error)
}

type DetailProvider interface {
	Source() string
	FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error)
}

type SearchProvider interface {
	Source() string
	SearchMovie(ctx context.Context, keyword string) ([]MovieSearchCandidate, error)
}

type FilmographyStore interface {
	GetActress(ctx context.Context, id int) (Actress, error)
	UpsertSourceFilmographyItem(ctx context.Context, item FilmographyItem) (bool, error)
	ResolveFilmographyItem(ctx context.Context, item FilmographyItem) (ResolveOutcome, error)
	RefreshResolvedActress(ctx context.Context, actressID int) (int, error)
	// GetActressFilmographyNumbers returns the distinct normalized numbers a
	// given source has recorded for an actress (used for identity alignment).
	GetActressFilmographyNumbers(ctx context.Context, actressID int, source string) ([]string, error)
}

type MovieDetailStore interface {
	UpsertSourceMovieDetail(ctx context.Context, detail MovieDetail) error
	FindSupplementMovieForDetail(ctx context.Context, detail MovieDetail) (int64, error)
	UpsertSupplementMovieFieldValues(ctx context.Context, supplementMovieID int64, detail MovieDetail) error
	RefreshResolvedMovie(ctx context.Context, supplementMovieID int64) (int, error)
}

type ResolvedActressVideoQuery struct {
	ActressID    int
	Page         int
	PageSize     int
	ServiceCode  string
	Year         int
	SortBy       string
	IncludeTotal bool
}

type SupplementJob struct {
	ID                int64      `json:"id"`
	Source            string     `json:"source"`
	JobType           string     `json:"job_type"`
	LocalActressID    *int       `json:"local_actress_id,omitempty"`
	SourceActorID     *string    `json:"source_actor_id,omitempty"`
	SourceActorName   *string    `json:"source_actor_name,omitempty"`
	SourceMovieID     *string    `json:"source_movie_id,omitempty"`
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
	AttemptCount      int        `json:"attempt_count"`
	NextRunAt         *time.Time `json:"next_run_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

type SupplementJobQuery struct {
	Page           int
	PageSize       int
	Source         string
	Status         string
	LocalActressID int
	ErrorProvider  string
	ErrorReason    string
}

type SupplementJobStartResult struct {
	JobID    int64  `json:"job_id"`
	Status   string `json:"status"`
	Existing bool   `json:"existing,omitempty"`
	Source   string `json:"source,omitempty"`
}

type SupplementMovieDetailBatchJobResult struct {
	Queued   int     `json:"queued"`
	Existing int     `json:"existing"`
	Skipped  int     `json:"skipped"`
	JobIDs   []int64 `json:"job_ids"`
}

type SupplementMovieDetailBatchJobRequest struct {
	SourceMovieIDs []string `json:"source_movie_ids"`
	LocalActressID int      `json:"actress_id,omitempty"`
}

type SupplementJobActionResult struct {
	JobID  int64  `json:"job_id"`
	Status string `json:"status"`
}

type SupplementMovieManualActionRequest struct {
	ContentID string `json:"content_id,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type SupplementMovieManualActionResult struct {
	SupplementMovieID int64  `json:"supplement_movie_id"`
	Status            string `json:"status"`
	MatchedContentID  string `json:"matched_content_id,omitempty"`
	ResolvedRefreshed int    `json:"resolved_refreshed"`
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
	ID                  int64     `json:"id"`
	CanonicalNumber     *string   `json:"canonical_number,omitempty"`
	DvdID               *string   `json:"dvd_id,omitempty"`
	Title               *string   `json:"title,omitempty"`
	ReleaseDate         *string   `json:"release_date,omitempty"`
	MatchedContentID    *string   `json:"matched_content_id,omitempty"`
	Status              string    `json:"status"`
	Confidence          float64   `json:"confidence"`
	NumberFamily        *string   `json:"number_family,omitempty"`
	MatchStatus         string    `json:"match_status,omitempty"`
	MatchReason         *string   `json:"match_reason,omitempty"`
	MatchCandidateCount int       `json:"match_candidate_count,omitempty"`
	Source              *string   `json:"source,omitempty"`
	SourceMovieID       *string   `json:"source_movie_id,omitempty"`
	SourceURL           *string   `json:"source_url,omitempty"`
	LocalActressID      *int      `json:"local_actress_id,omitempty"`
	ActressName         *string   `json:"actress_name,omitempty"`
	UpdatedAt           time.Time `json:"updated_at"`
	// Enriched display fields so the movie list can show a poster thumbnail and
	// key metadata. cover_url is stored on the row; the rest are the
	// best-confidence value resolved from supplement_movie_field_values.
	CoverURL      *string `json:"cover_url,omitempty"`
	CoverThumbURL *string `json:"cover_thumb_url,omitempty"`
	RuntimeMins   *string `json:"runtime_mins,omitempty"`
	MakerName     *string `json:"maker_name,omitempty"`
	LabelName     *string `json:"label_name,omitempty"`
	SeriesName    *string `json:"series_name,omitempty"`
	CategoryNames *string `json:"category_names,omitempty"`
}

type SupplementMovieSources struct {
	Movie           SupplementMovieSummary          `json:"movie"`
	Identities      []SupplementMovieIdentity       `json:"identities"`
	Details         []SupplementMovieSourceDetail   `json:"details"`
	FieldValues     []SupplementMovieFieldValue     `json:"field_values"`
	ChosenFields    []SupplementMovieFieldValue     `json:"chosen_fields"`
	MatchCandidates []SupplementMovieMatchCandidate `json:"match_candidates"`
	ManualActions   []SupplementMovieManualAction   `json:"manual_actions,omitempty"`
}

type SupplementMovieIdentity struct {
	Source           string    `json:"source"`
	SourceMovieID    string    `json:"source_movie_id"`
	SourceURL        *string   `json:"source_url,omitempty"`
	RawNumber        *string   `json:"raw_number,omitempty"`
	NormalizedNumber *string   `json:"normalized_number,omitempty"`
	Confidence       float64   `json:"confidence"`
	CreatedAt        time.Time `json:"created_at"`
}

type SupplementMovieSourceDetail struct {
	Source           string    `json:"source"`
	SourceMovieID    string    `json:"source_movie_id"`
	SourceURL        *string   `json:"source_url,omitempty"`
	RawNumber        *string   `json:"raw_number,omitempty"`
	NormalizedNumber *string   `json:"normalized_number,omitempty"`
	Title            *string   `json:"title,omitempty"`
	ReleaseDate      *string   `json:"release_date,omitempty"`
	RuntimeMins      *int      `json:"runtime_mins,omitempty"`
	CoverURL         *string   `json:"cover_url,omitempty"`
	MakerName        *string   `json:"maker_name,omitempty"`
	LabelName        *string   `json:"label_name,omitempty"`
	SeriesName       *string   `json:"series_name,omitempty"`
	Summary          *string   `json:"summary,omitempty"`
	Score            *float64  `json:"score,omitempty"`
	Genres           []string  `json:"genres,omitempty"`
	ActorNames       []string  `json:"actor_names,omitempty"`
	SampleImageURLs  []string  `json:"sample_image_urls,omitempty"`
	FetchedAt        time.Time `json:"fetched_at"`
}

type SupplementMovieFieldValue struct {
	FieldName  string    `json:"field_name"`
	FieldValue string    `json:"field_value"`
	Source     string    `json:"source"`
	Confidence float64   `json:"confidence"`
	FetchedAt  time.Time `json:"fetched_at"`
}

type SupplementMovieMatchCandidate struct {
	CandidateContentID string          `json:"candidate_content_id"`
	Score              float64         `json:"score"`
	Status             string          `json:"status"`
	ReasonsJSON        json.RawMessage `json:"reasons_json,omitempty"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

type SupplementMovieManualAction struct {
	Action            string    `json:"action"`
	ContentID         *string   `json:"content_id,omitempty"`
	PreviousStatus    *string   `json:"previous_status,omitempty"`
	PreviousContentID *string   `json:"previous_content_id,omitempty"`
	Reason            *string   `json:"reason,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

type SupplementMovieQuery struct {
	Page              int
	PageSize          int
	Matched           *bool
	Source            string
	LocalActressID    int
	Q                 string
	MissingCover      *bool
	MissingRuntime    *bool
	MissingMaker      *bool
	MissingCategories *bool
	MaxCompleteness   int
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
