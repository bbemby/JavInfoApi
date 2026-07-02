package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const avbaseSourceName = "avbase"

const (
	avbasePageSize            = 30
	avbaseMaxFilmographyItems = 3000
	avbaseMaxResponseBytes    = 10 << 20

	// Pages 2..N of a talent filmography are independent GETs. Fetch a bounded
	// number concurrently instead of strictly serially — a ~100-page talent was
	// minutes of back-to-back round-trips. Each page also gets a few attempts so
	// one transient blip does not force the whole multi-page fetch to restart.
	avbaseFilmographyPageConcurrency = 5
	avbaseFilmographyPageAttempts    = 3
)

var nextDataScriptRE = regexp.MustCompile(`(?s)<script[^>]+id=["']__NEXT_DATA__["'][^>]*>(.*?)</script>`)

type AVBaseClient struct {
	baseURL       string
	httpClient    *http.Client
	mu            sync.Mutex
	cachedBuildID string
	buildIDUntil  time.Time
}

func NewAVBaseClient() *AVBaseClient {
	return NewAVBaseClientWithBaseURL("https://www.avbase.net/")
}

func NewAVBaseClientWithBaseURL(baseURL string) *AVBaseClient {
	if !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}
	return &AVBaseClient{
		baseURL:    baseURL,
		httpClient: newSourceHTTPClient(30 * time.Second),
	}
}

func (c *AVBaseClient) Source() string { return avbaseSourceName }

func (c *AVBaseClient) GetAllTalentFilmography(ctx context.Context, name string) ([]FilmographyItem, error) {
	first, err := c.fetchTalentFilmographyPage(ctx, name, 1)
	if err != nil {
		return nil, err
	}
	if first.PageProps.Total > avbaseMaxFilmographyItems {
		return nil, fmt.Errorf("avbase filmography too large: %d", first.PageProps.Total)
	}
	items := c.convertTalentResponse(first)
	totalPages := (first.PageProps.Total + avbasePageSize - 1) / avbasePageSize
	if totalPages <= 1 {
		return items, nil
	}

	// Fetch pages 2..N with bounded concurrency; each goroutine writes its own
	// slice slot (distinct index -> no shared-state race), then we reassemble in
	// page order so the merged filmography stays deterministic. The first page
	// error cancels the rest and fails the fetch, preserving the previous
	// all-or-nothing correctness (never a silently truncated filmography).
	pages := make([][]FilmographyItem, totalPages+1)
	sem := make(chan struct{}, avbaseFilmographyPageConcurrency)
	fetchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for page := 2; page <= totalPages; page++ {
		wg.Add(1)
		go func(page int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-fetchCtx.Done():
				return
			}
			resp, err := c.fetchTalentFilmographyPage(fetchCtx, name, page)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("avbase filmography page %d: %w", page, err)
					cancel()
				}
				mu.Unlock()
				return
			}
			pages[page] = c.convertTalentResponse(resp)
		}(page)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	for page := 2; page <= totalPages; page++ {
		items = append(items, pages[page]...)
	}
	return items, nil
}

// fetchTalentFilmographyPage fetches one filmography page, retrying a bounded
// number of times on transient failures so a single flaky page does not discard
// the whole multi-page fetch. Context cancellation stops retries immediately.
func (c *AVBaseClient) fetchTalentFilmographyPage(ctx context.Context, name string, page int) (*avbaseTalentResponse, error) {
	var lastErr error
	for attempt := 1; attempt <= avbaseFilmographyPageAttempts; attempt++ {
		resp, err := c.getTalentFilmographyPage(ctx, name, page)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt < avbaseFilmographyPageAttempts {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * 300 * time.Millisecond):
			}
		}
	}
	return nil, lastErr
}

func (c *AVBaseClient) getBuildID(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.cachedBuildID != "" && time.Now().Before(c.buildIDUntil) {
		buildID := c.cachedBuildID
		c.mu.Unlock()
		return buildID, nil
	}
	c.mu.Unlock()

	body, err := c.get(ctx, c.baseURL)
	if err != nil {
		return "", err
	}
	matches := nextDataScriptRE.FindSubmatch(body)
	if len(matches) < 2 {
		return "", fmt.Errorf("avbase build id not found")
	}
	var data struct {
		BuildID string `json:"buildId"`
	}
	if err := json.Unmarshal([]byte(html.UnescapeString(string(matches[1]))), &data); err != nil {
		return "", err
	}
	if data.BuildID == "" {
		return "", fmt.Errorf("avbase build id is empty")
	}

	c.mu.Lock()
	c.cachedBuildID = data.BuildID
	c.buildIDUntil = time.Now().Add(2 * time.Hour)
	c.mu.Unlock()
	return data.BuildID, nil
}

type avbaseStaleBuildError struct {
	status string
}

func (e avbaseStaleBuildError) Error() string {
	return "avbase request failed: " + e.status
}

func (c *AVBaseClient) getTalentFilmographyPage(ctx context.Context, name string, page int) (*avbaseTalentResponse, error) {
	body, err := c.getTalentFilmographyPageBody(ctx, name, page)
	if _, ok := err.(avbaseStaleBuildError); ok {
		c.clearBuildID()
		body, err = c.getTalentFilmographyPageBody(ctx, name, page)
	}
	if err != nil {
		return nil, err
	}
	var resp avbaseTalentResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *AVBaseClient) getTalentFilmographyPageBody(ctx context.Context, name string, page int) ([]byte, error) {
	buildID, err := c.getBuildID(ctx)
	if err != nil {
		return nil, err
	}
	apiURL := c.baseURL + "_next/data/" + url.PathEscape(buildID) + "/talents/" + url.PathEscape(name) + ".json"
	if page > 1 {
		apiURL += "?page=" + strconv.Itoa(page)
	}
	return c.get(ctx, apiURL)
}

func (c *AVBaseClient) FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error) {
	body, err := c.getMovieDetailBody(ctx, sourceMovieID)
	if _, ok := err.(avbaseStaleBuildError); ok {
		c.clearBuildID()
		body, err = c.getMovieDetailBody(ctx, sourceMovieID)
	}
	if err != nil {
		return MovieDetail{}, err
	}
	var resp avbaseWorkDetailResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return MovieDetail{}, err
	}
	return c.convertWorkDetailResponse(sourceMovieID, body, &resp), nil
}

func (c *AVBaseClient) getMovieDetailBody(ctx context.Context, sourceMovieID string) ([]byte, error) {
	buildID, err := c.getBuildID(ctx)
	if err != nil {
		return nil, err
	}
	apiURL := c.baseURL + "_next/data/" + url.PathEscape(buildID) + "/works/" + url.PathEscape(sourceMovieID) + ".json?id=" + url.QueryEscape(sourceMovieID)
	return c.get(ctx, apiURL)
}

func (c *AVBaseClient) clearBuildID() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cachedBuildID = ""
	c.buildIDUntil = time.Time{}
}

func (c *AVBaseClient) get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X) AppleWebKit/537.36 Chrome/124 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/json")
	req.Header.Set("Accept-Language", "ja,en-US;q=0.9,en;q=0.8")
	req.Header.Set("Referer", c.baseURL)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusNotFound && strings.Contains(rawURL, "/_next/data/") {
			return nil, avbaseStaleBuildError{status: resp.Status}
		}
		return nil, fmt.Errorf("avbase request failed: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, avbaseMaxResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > avbaseMaxResponseBytes {
		return nil, fmt.Errorf("avbase response too large")
	}
	return body, nil
}

func (c *AVBaseClient) convertTalentResponse(resp *avbaseTalentResponse) []FilmographyItem {
	items := make([]FilmographyItem, 0, len(resp.PageProps.Works))
	talentID := ""
	if resp.PageProps.Talent.ID != 0 {
		talentID = strconv.Itoa(resp.PageProps.Talent.ID)
	}
	for _, work := range resp.PageProps.Works {
		sourceMovieID, rawNumber, normalizedNumber := avbaseMovieIdentity(work.Prefix, work.WorkID)
		actorNames := make([]string, 0, len(work.Actors))
		for _, actor := range work.Actors {
			if strings.TrimSpace(actor.Name) != "" {
				actorNames = append(actorNames, actor.Name)
			}
		}
		var releaseDate *time.Time
		if parsed, err := time.Parse("2006-01-02", work.MinDate); err == nil {
			releaseDate = &parsed
		}
		raw, _ := json.Marshal(work)
		items = append(items, FilmographyItem{
			Source:           avbaseSourceName,
			SourceActorID:    talentID,
			SourceActorName:  resp.PageProps.Talent.Name,
			SourceMovieID:    sourceMovieID,
			SourceURL:        c.baseURL + "works/" + url.PathEscape(sourceMovieID),
			RawNumber:        rawNumber,
			NormalizedNumber: normalizedNumber,
			Title:            work.Title,
			ReleaseDate:      releaseDate,
			ActorNames:       actorNames,
			RawData:          raw,
		})
	}
	return items
}

func parseAVBaseDate(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	layouts := []string{
		"2006-01-02",
		time.RFC3339,
		"Mon Jan 02 2006 15:04:05 GMT-0700",
	}
	if idx := strings.Index(raw, " ("); idx > 0 {
		raw = strings.TrimSpace(raw[:idx])
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return &parsed
		}
	}
	return nil
}

func (c *AVBaseClient) convertWorkDetailResponse(sourceMovieID string, raw []byte, resp *avbaseWorkDetailResponse) MovieDetail {
	work := resp.PageProps.Work
	if sourceMovieID == "" {
		sourceMovieID, _, _ = avbaseMovieIdentity(work.Prefix, work.WorkID)
	}
	rawNumber := strings.TrimSpace(work.WorkID)
	normalizedNumber := normalizeMovieNumber(rawNumber)
	displayNumber := displayDVDID(firstNonEmpty(rawNumber, sourceMovieID))
	primaryProduct := work.primaryProduct()
	releaseDate := parseAVBaseDate(firstNonEmpty(work.MinDate, primaryProduct.Date))
	categoryNames := make([]string, 0, len(work.Genres))
	for _, genre := range work.Genres {
		if name := strings.TrimSpace(genre.Name); name != "" {
			categoryNames = append(categoryNames, name)
		}
	}
	actorNames := make([]string, 0, len(work.Actors)+len(work.Casts))
	for _, actor := range work.Actors {
		if name := strings.TrimSpace(actor.Name); name != "" {
			actorNames = append(actorNames, name)
		}
	}
	if len(actorNames) == 0 {
		for _, cast := range work.Casts {
			if name := strings.TrimSpace(cast.Actor.Name); name != "" {
				actorNames = append(actorNames, name)
			}
		}
	}
	sampleImageURLs := make([]string, 0, len(work.SampleImages))
	for _, image := range work.SampleImages {
		if imageURL := strings.TrimSpace(firstNonEmpty(image.URL, image.ImageURL)); imageURL != "" {
			sampleImageURLs = append(sampleImageURLs, imageURL)
		}
	}
	if len(sampleImageURLs) == 0 {
		sampleImageURLs = append(sampleImageURLs, primaryProduct.SampleImageURLs.URLs()...)
		for _, image := range primaryProduct.SampleImages {
			if imageURL := strings.TrimSpace(firstNonEmpty(image.URL, image.ImageURL)); imageURL != "" {
				sampleImageURLs = append(sampleImageURLs, imageURL)
			}
		}
	}
	var runtimeMins *int
	if work.Duration > 0 {
		runtimeMins = &work.Duration
	} else if work.RuntimeMins > 0 {
		runtimeMins = &work.RuntimeMins
	} else if parsed, err := strconv.Atoi(strings.TrimSpace(primaryProduct.ItemInfo.Volume)); err == nil && parsed > 0 {
		runtimeMins = &parsed
	}
	return MovieDetail{
		Source:           avbaseSourceName,
		SourceMovieID:    sourceMovieID,
		SourceURL:        c.baseURL + "works/" + url.PathEscape(sourceMovieID),
		RawNumber:        rawNumber,
		NormalizedNumber: normalizedNumber,
		DisplayNumber:    displayNumber,
		Title:            work.Title,
		ReleaseDate:      releaseDate,
		RuntimeMins:      runtimeMins,
		MakerName:        firstNonEmpty(work.Maker.Name, primaryProduct.Maker.Name),
		LabelName:        firstNonEmpty(work.Label.Name, primaryProduct.Label.Name),
		SeriesName:       firstNonEmpty(work.Series.Name, primaryProduct.Series.Name),
		CategoryNames:    categoryNames,
		ActorNames:       actorNames,
		CoverURL:         firstNonEmpty(work.ImageURL, work.CoverURL, primaryProduct.ImageURL),
		CoverThumbURL:    firstNonEmpty(work.ThumbnailURL, work.CoverThumbURL, primaryProduct.ThumbnailURL),
		SampleImageURLs:  sampleImageURLs,
		SampleMovieURL:   work.SampleMovieURL,
		RawData:          raw,
		FetchedAt:        time.Now().UTC(),
	}
}

func (w avbaseWorkDetail) primaryProduct() avbaseProductDetail {
	for _, product := range w.Products {
		return product
	}
	return avbaseProductDetail{}
}

type avbaseTalentResponse struct {
	PageProps struct {
		Talent struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"talent"`
		Works []avbaseWorkResponse `json:"works"`
		Total int                  `json:"total"`
		Page  int                  `json:"page"`
	} `json:"pageProps"`
}

type avbaseWorkResponse struct {
	ID      int    `json:"id"`
	Prefix  string `json:"prefix"`
	WorkID  string `json:"work_id"`
	Title   string `json:"title"`
	MinDate string `json:"min_date"`
	Actors  []struct {
		Name string `json:"name"`
	} `json:"actors"`
}

type avbaseWorkDetailResponse struct {
	PageProps struct {
		Work avbaseWorkDetail `json:"work"`
	} `json:"pageProps"`
}

type avbaseWorkDetail struct {
	ID             int                `json:"id"`
	Prefix         string             `json:"prefix"`
	WorkID         string             `json:"work_id"`
	Title          string             `json:"title"`
	MinDate        string             `json:"min_date"`
	Duration       int                `json:"duration"`
	RuntimeMins    int                `json:"runtime_mins"`
	ImageURL       string             `json:"image_url"`
	CoverURL       string             `json:"cover_url"`
	ThumbnailURL   string             `json:"thumbnail_url"`
	CoverThumbURL  string             `json:"cover_thumb_url"`
	SampleMovieURL string             `json:"sample_movie_url"`
	Maker          avbaseNamedValue   `json:"maker"`
	Label          avbaseNamedValue   `json:"label"`
	Series         avbaseNamedValue   `json:"series"`
	Genres         []avbaseNamedValue `json:"genres"`
	Actors         []avbaseNamedValue `json:"actors"`
	Casts          []struct {
		Actor avbaseNamedValue `json:"actor"`
	} `json:"casts"`
	Products     []avbaseProductDetail `json:"products"`
	SampleImages []struct {
		URL      string `json:"url"`
		ImageURL string `json:"image_url"`
	} `json:"sample_images"`
}

type avbaseProductDetail struct {
	Date         string           `json:"date"`
	ImageURL     string           `json:"image_url"`
	ThumbnailURL string           `json:"thumbnail_url"`
	Maker        avbaseNamedValue `json:"maker"`
	Label        avbaseNamedValue `json:"label"`
	Series       avbaseNamedValue `json:"series"`
	ItemInfo     struct {
		Volume string `json:"volume"`
	} `json:"iteminfo"`
	SampleImageURLs avbaseImageRefs `json:"sample_image_urls"`
	SampleImages    []struct {
		URL      string `json:"url"`
		ImageURL string `json:"image_url"`
	} `json:"sample_images"`
}

type avbaseImageRefs []avbaseImageRef

func (refs avbaseImageRefs) URLs() []string {
	urls := make([]string, 0, len(refs))
	for _, ref := range refs {
		if imageURL := strings.TrimSpace(firstNonEmpty(ref.URL, ref.ImageURL)); imageURL != "" {
			urls = append(urls, imageURL)
		}
	}
	return urls
}

func (refs *avbaseImageRefs) UnmarshalJSON(data []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	parsed := make([]avbaseImageRef, 0, len(raw))
	for _, item := range raw {
		var asString string
		if err := json.Unmarshal(item, &asString); err == nil {
			parsed = append(parsed, avbaseImageRef{URL: asString})
			continue
		}
		var asObject avbaseImageRef
		if err := json.Unmarshal(item, &asObject); err != nil {
			return err
		}
		parsed = append(parsed, asObject)
	}
	*refs = parsed
	return nil
}

type avbaseImageRef struct {
	URL      string `json:"url"`
	ImageURL string `json:"image_url"`
}

type avbaseNamedValue struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}
