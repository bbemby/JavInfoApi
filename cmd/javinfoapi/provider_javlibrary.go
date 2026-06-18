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
	"strings"
	"time"
)

type JavLibraryClient struct {
	baseURL    string
	httpClient *http.Client
}

func NewJavLibraryClient() *JavLibraryClient {
	return NewJavLibraryClientWithBaseURL("https://www.javlibrary.com/ja/")
}

func NewJavLibraryClientWithBaseURL(baseURL string) *JavLibraryClient {
	return &JavLibraryClient{
		baseURL:    strings.TrimRight(baseURL, "/") + "/",
		httpClient: newSourceHTTPClient(30 * time.Second),
	}
}

func (c *JavLibraryClient) Source() string { return javlibrarySourceName }

func (c *JavLibraryClient) FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error) {
	sourceMovieID = strings.TrimSpace(sourceMovieID)
	if sourceMovieID == "" {
		return MovieDetail{}, fmt.Errorf("source_movie_id is required")
	}
	detailURL := c.detailURL(sourceMovieID)
	body, finalURL, err := c.get(ctx, detailURL)
	if err != nil {
		return MovieDetail{}, err
	}
	if javLibraryIsBlockedPage(string(body)) {
		return MovieDetail{}, fmt.Errorf("javlibrary cloudflare challenge returned")
	}
	detail := c.convertDetail(sourceMovieID, finalURL, body)
	if detail.Title == "" && detail.CoverURL == "" {
		return MovieDetail{}, fmt.Errorf("javlibrary detail page did not contain movie data")
	}
	return detail, nil
}

func (c *JavLibraryClient) SearchMovie(ctx context.Context, keyword string) ([]MovieSearchCandidate, error) {
	keyword = strings.TrimSpace(movieDetailSearchKeyword(keyword))
	if keyword == "" {
		return nil, nil
	}
	searchURL := c.baseURL + "vl_searchbyid.php?keyword=" + url.QueryEscape(keyword)
	body, finalURL, err := c.get(ctx, searchURL)
	if err != nil {
		return nil, err
	}
	if javLibraryIsBlockedPage(string(body)) {
		return nil, fmt.Errorf("javlibrary cloudflare challenge returned")
	}
	if strings.Contains(finalURL, "?v=") || strings.Contains(finalURL, "&v=") {
		detail := c.convertDetail(javLibrarySourceMovieIDFromURL(finalURL), finalURL, body)
		return []MovieSearchCandidate{javLibraryCandidateFromDetail(keyword, detail)}, nil
	}
	return c.convertSearchResults(finalURL, keyword, body), nil
}

func (c *JavLibraryClient) detailURL(sourceMovieID string) string {
	if parsed, err := url.Parse(sourceMovieID); err == nil && parsed.Host != "" {
		return parsed.String()
	}
	if strings.HasPrefix(strings.ToLower(sourceMovieID), "javli") {
		return c.baseURL + "?v=" + url.QueryEscape(sourceMovieID)
	}
	return c.baseURL + "vl_searchbyid.php?keyword=" + url.QueryEscape(displayDVDID(sourceMovieID))
}

func (c *JavLibraryClient) get(ctx context.Context, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X) AppleWebKit/537.36 Chrome/124 Safari/537.36")
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Accept-Language", "ja,en-US;q=0.9,en;q=0.8")
	req.Header.Set("Referer", c.baseURL)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, avbaseMaxResponseBytes+1))
	blocked := javLibraryIsBlockedPage(string(raw)) || looksLikeCloudflareChallenge(resp.StatusCode, raw)
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	if ok && !blocked {
		return raw, resp.Request.URL.String(), readErr
	}
	// Cloudflare challenge or upstream error — retry through FlareSolverr if configured.
	if blocked {
		if body, finalURL, cfErr := fetchViaCFSolver(ctx, rawURL, c.baseURL); cfErr == nil && !javLibraryIsBlockedPage(string(body)) {
			return body, finalURL, nil
		}
		return nil, resp.Request.URL.String(), fmt.Errorf("javlibrary cloudflare challenge returned")
	}
	return nil, resp.Request.URL.String(), fmt.Errorf("javlibrary request failed: %s", resp.Status)
}

func (c *JavLibraryClient) convertDetail(sourceMovieID, detailURL string, raw []byte) MovieDetail {
	text := string(raw)
	fields := javLibraryDetailFields(text)
	rawNumber := firstNonEmpty(fields["video_id"], displayDVDID(sourceMovieID))
	coverURL := c.absoluteURL(javLibraryCover(text))
	rawData, _ := json.Marshal(map[string]any{
		"source_url": detailURL,
		"fields":     fields,
	})
	return MovieDetail{
		Source:           javlibrarySourceName,
		SourceMovieID:    firstNonEmpty(javLibrarySourceMovieIDFromURL(detailURL), sourceMovieID),
		SourceURL:        detailURL,
		RawNumber:        rawNumber,
		NormalizedNumber: normalizeMovieNumber(rawNumber),
		DisplayNumber:    displayDVDID(rawNumber),
		Title:            javLibraryTitle(text),
		ReleaseDate:      fanzaParseDate(fields["video_date"]),
		RuntimeMins:      fanzaParseRuntime(fields["video_length"]),
		MakerName:        fields["video_maker"],
		LabelName:        fields["video_label"],
		SeriesName:       fields["video_series"],
		CategoryNames:    nonNilStringSlice(javLibraryListField(text, "video_genres")),
		ActorNames:       nonNilStringSlice(javLibraryListField(text, "video_cast")),
		CoverURL:         coverURL,
		CoverThumbURL:    coverURL,
		RawData:          rawData,
		FetchedAt:        time.Now().UTC(),
	}
}

func (c *JavLibraryClient) convertSearchResults(searchURL, keyword string, raw []byte) []MovieSearchCandidate {
	text := string(raw)
	linkRegex := regexp.MustCompile(`(?is)<div[^>]+class=["'][^"']*\bvideo\b[^"']*["'][^>]*id=["']vid_([^"']+)["'][^>]*>.*?<a[^>]+href=["']([^"']+)["'][^>]*>(.*?)</a>`)
	candidates := []MovieSearchCandidate{}
	seen := map[string]struct{}{}
	for _, match := range linkRegex.FindAllStringSubmatch(text, -1) {
		if len(match) != 4 {
			continue
		}
		sourceMovieID := strings.TrimSpace(match[1])
		if sourceMovieID == "" {
			sourceMovieID = javLibrarySourceMovieIDFromURL(match[2])
		}
		if sourceMovieID == "" {
			continue
		}
		if _, ok := seen[sourceMovieID]; ok {
			continue
		}
		seen[sourceMovieID] = struct{}{}
		block := match[3]
		rawNumber := firstNonEmpty(javLibrarySearchNumber(block), displayDVDID(sourceMovieID))
		candidates = append(candidates, MovieSearchCandidate{
			Source:           javlibrarySourceName,
			SourceMovieID:    sourceMovieID,
			SourceURL:        c.absoluteURL(html.UnescapeString(match[2])),
			RawNumber:        rawNumber,
			NormalizedNumber: normalizeMovieNumber(rawNumber),
			DisplayNumber:    displayDVDID(rawNumber),
			Title:            javLibrarySearchTitle(block),
			CoverURL:         c.absoluteURL(javLibraryFirstImage(block)),
			Confidence:       javLibrarySearchConfidence(keyword, rawNumber),
		})
	}
	return candidates
}

func (c *JavLibraryClient) absoluteURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if parsed.IsAbs() {
		return parsed.String()
	}
	base, err := url.Parse(c.baseURL)
	if err != nil {
		return raw
	}
	return base.ResolveReference(parsed).String()
}

func javLibraryCandidateFromDetail(keyword string, detail MovieDetail) MovieSearchCandidate {
	return MovieSearchCandidate{
		Source:           javlibrarySourceName,
		SourceMovieID:    detail.SourceMovieID,
		SourceURL:        detail.SourceURL,
		RawNumber:        detail.RawNumber,
		NormalizedNumber: detail.NormalizedNumber,
		DisplayNumber:    detail.DisplayNumber,
		Title:            detail.Title,
		ReleaseDate:      detail.ReleaseDate,
		CoverURL:         detail.CoverURL,
		Confidence:       javLibrarySearchConfidence(keyword, detail.RawNumber),
		RawData:          detail.RawData,
	}
}

func javLibraryDetailFields(text string) map[string]string {
	fields := map[string]string{}
	for _, id := range []string{"video_id", "video_date", "video_length", "video_maker", "video_label", "video_series"} {
		if value := javLibraryItemText(text, id); value != "" {
			fields[id] = value
		}
	}
	return fields
}

func javLibraryItemText(text, id string) string {
	block := javLibraryBlockByID(text, id)
	block = regexp.MustCompile(`(?is)<span[^>]+class=["']header["'][^>]*>.*?</span>`).ReplaceAllString(block, " ")
	return javLibraryCleanHTML(block)
}

func javLibraryBlockByID(text, id string) string {
	match := regexp.MustCompile(`(?is)<div[^>]+id=["']` + regexp.QuoteMeta(id) + `["'][^>]*>(.*?)</div>`).FindStringSubmatch(text)
	if len(match) == 2 {
		return match[1]
	}
	return ""
}

func javLibraryCleanHTML(value string) string {
	value = regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	value = strings.Join(strings.Fields(value), " ")
	return strings.TrimSpace(value)
}

func javLibraryTitle(text string) string {
	if match := regexp.MustCompile(`(?is)<div[^>]+id=["']video_title["'][^>]*>.*?<h3[^>]*>(.*?)</h3>`).FindStringSubmatch(text); len(match) == 2 {
		title := javLibraryCleanHTML(match[1])
		if number := javLibraryItemText(text, "video_id"); number != "" {
			title = strings.TrimSpace(strings.TrimPrefix(title, number))
		}
		return title
	}
	return ""
}

func javLibraryCover(text string) string {
	for _, pattern := range []string{
		`(?is)<img[^>]+id=["']video_jacket_img["'][^>]+src=["']([^"']+)["']`,
		`(?is)<img[^>]+src=["']([^"']+)["'][^>]+id=["']video_jacket_img["']`,
	} {
		if match := regexp.MustCompile(pattern).FindStringSubmatch(text); len(match) == 2 {
			return html.UnescapeString(strings.TrimSpace(match[1]))
		}
	}
	return ""
}

func javLibraryListField(text, id string) []string {
	block := javLibraryBlockByID(text, id)
	items := []string{}
	for _, match := range regexp.MustCompile(`(?is)<a[^>]*>(.*?)</a>`).FindAllStringSubmatch(block, -1) {
		if len(match) == 2 {
			if value := javLibraryCleanHTML(match[1]); value != "" {
				items = append(items, value)
			}
		}
	}
	return items
}

func javLibrarySourceMovieIDFromURL(rawURL string) string {
	parsed, err := url.Parse(html.UnescapeString(strings.TrimSpace(rawURL)))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(parsed.Query().Get("v"))
}

func javLibrarySearchNumber(text string) string {
	if match := regexp.MustCompile(`(?is)<div[^>]+class=["'][^"']*\bid\b[^"']*["'][^>]*>(.*?)</div>`).FindStringSubmatch(text); len(match) == 2 {
		return javLibraryCleanHTML(match[1])
	}
	return ""
}

func javLibrarySearchTitle(text string) string {
	if match := regexp.MustCompile(`(?is)<div[^>]+class=["'][^"']*\btitle\b[^"']*["'][^>]*>(.*?)</div>`).FindStringSubmatch(text); len(match) == 2 {
		return javLibraryCleanHTML(match[1])
	}
	return javLibraryCleanHTML(text)
}

func javLibraryFirstImage(text string) string {
	if match := regexp.MustCompile(`(?is)<img[^>]+src=["']([^"']+)["']`).FindStringSubmatch(text); len(match) == 2 {
		return html.UnescapeString(strings.TrimSpace(match[1]))
	}
	return ""
}

func javLibrarySearchConfidence(keyword, rawNumber string) float64 {
	if normalizeMovieNumber(keyword) == normalizeMovieNumber(rawNumber) {
		return 0.9
	}
	return 0.6
}

func javLibraryIsBlockedPage(text string) bool {
	lowered := strings.ToLower(text)
	return strings.Contains(lowered, "just a moment") ||
		strings.Contains(lowered, "cloudflare") ||
		strings.Contains(lowered, "enable javascript and cookies")
}
