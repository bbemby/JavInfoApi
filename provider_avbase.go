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
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (c *AVBaseClient) Source() string { return avbaseSourceName }

func (c *AVBaseClient) GetAllTalentFilmography(ctx context.Context, name string) ([]FilmographyItem, error) {
	first, err := c.getTalentFilmographyPage(ctx, name, 1)
	if err != nil {
		return nil, err
	}
	items := c.convertTalentResponse(first)
	totalPages := (first.PageProps.Total + 29) / 30
	for page := 2; page <= totalPages; page++ {
		resp, err := c.getTalentFilmographyPage(ctx, name, page)
		if err != nil {
			return nil, err
		}
		items = append(items, c.convertTalentResponse(resp)...)
	}
	return items, nil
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

func (c *AVBaseClient) getTalentFilmographyPage(ctx context.Context, name string, page int) (*avbaseTalentResponse, error) {
	buildID, err := c.getBuildID(ctx)
	if err != nil {
		return nil, err
	}
	apiURL := c.baseURL + "_next/data/" + url.PathEscape(buildID) + "/talents/" + url.PathEscape(name) + ".json"
	if page > 1 {
		apiURL += "?page=" + strconv.Itoa(page)
	}

	body, err := c.get(ctx, apiURL)
	if err != nil {
		return nil, err
	}
	var resp avbaseTalentResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *AVBaseClient) get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X) AppleWebKit/537.36 Chrome/124 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/json")
	req.Header.Set("Referer", c.baseURL)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("avbase request failed: %s", resp.Status)
	}
	return io.ReadAll(resp.Body)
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
