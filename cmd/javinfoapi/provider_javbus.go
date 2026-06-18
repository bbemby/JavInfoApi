package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

type JavBusClient struct {
	baseURL    string
	httpClient *http.Client
}

func NewJavBusClient() *JavBusClient {
	return NewJavBusClientWithBaseURL("https://www.javbus.com/")
}

func NewJavBusClientWithBaseURL(baseURL string) *JavBusClient {
	return &JavBusClient{
		baseURL:    strings.TrimRight(baseURL, "/") + "/",
		httpClient: newSourceHTTPClient(30 * time.Second),
	}
}

func (c *JavBusClient) Source() string { return javbusSourceName }

func (c *JavBusClient) FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error) {
	sourceMovieID = c.normalizeMovieID(sourceMovieID)
	if sourceMovieID == "" {
		return MovieDetail{}, fmt.Errorf("source_movie_id is required")
	}
	detailURL := c.baseURL + "ja/" + url.PathEscape(sourceMovieID)
	body, err := c.get(ctx, detailURL)
	if err != nil {
		return MovieDetail{}, err
	}
	if javbusIsAgeVerificationPage(string(body)) {
		return MovieDetail{}, fmt.Errorf("javbus age verification page returned")
	}
	detail := c.convertDetail(sourceMovieID, detailURL, body)
	if detail.Title == "" && detail.CoverURL == "" {
		return MovieDetail{}, fmt.Errorf("javbus detail page did not contain movie data")
	}
	return detail, nil
}

func (c *JavBusClient) SearchMovie(ctx context.Context, keyword string) ([]MovieSearchCandidate, error) {
	keyword = strings.TrimSpace(movieDetailSearchKeyword(keyword))
	if keyword == "" {
		return nil, nil
	}
	var candidates []MovieSearchCandidate
	seen := map[string]struct{}{}
	var lastErr error
	for _, searchPath := range []string{"ja/search/", "ja/uncensored/search/"} {
		searchURL := c.baseURL + searchPath + url.PathEscape(keyword)
		body, err := c.get(ctx, searchURL)
		if err != nil {
			lastErr = err
			continue
		}
		for _, candidate := range c.convertSearchResults(searchURL, keyword, body) {
			if _, ok := seen[candidate.SourceMovieID]; ok {
				continue
			}
			seen[candidate.SourceMovieID] = struct{}{}
			candidates = append(candidates, candidate)
		}
	}
	if len(candidates) > 0 {
		return candidates, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

func (c *JavBusClient) normalizeMovieID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if parsed, err := url.Parse(id); err == nil && parsed.Host != "" {
		id = path.Base(strings.TrimRight(parsed.Path, "/"))
	}
	return displayDVDID(id)
}

func (c *JavBusClient) get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html")
	// JavBus/Cloudflare serves the age-verification gate to any request missing an
	// Accept-Language header (a bot signal). Sending it returns the real page.
	req.Header.Set("Accept-Language", "ja,en-US;q=0.9,en;q=0.8")
	req.Header.Set("Referer", c.baseURL)
	req.AddCookie(&http.Cookie{Name: "existmag", Value: "all"})
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, avbaseMaxResponseBytes+1))
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	blocked := looksLikeCloudflareChallenge(resp.StatusCode, raw)
	if ok && !blocked {
		return raw, readErr
	}
	// Cloudflare challenge or upstream error — retry through FlareSolverr if configured.
	if blocked {
		if body, _, cfErr := fetchViaCFSolver(ctx, rawURL, c.baseURL); cfErr == nil && !looksLikeCloudflareChallenge(http.StatusOK, body) {
			return body, nil
		}
		return nil, fmt.Errorf("javbus cloudflare challenge returned")
	}
	return nil, fmt.Errorf("javbus request failed: %s", resp.Status)
}

func (c *JavBusClient) convertDetail(sourceMovieID, detailURL string, raw []byte) MovieDetail {
	text := string(raw)
	fields := javbusDetailFields(text)
	rawNumber := firstNonEmpty(fields["品番"], sourceMovieID)
	coverURL := c.absoluteURL(firstNonEmpty(
		javbusBigImageHref(text),
		javbusBigImageSrc(text),
	))
	rawData, _ := json.Marshal(map[string]any{
		"source_url": detailURL,
		"fields":     fields,
	})
	return MovieDetail{
		Source:           javbusSourceName,
		SourceMovieID:    sourceMovieID,
		SourceURL:        detailURL,
		RawNumber:        rawNumber,
		NormalizedNumber: normalizeMovieNumber(rawNumber),
		DisplayNumber:    displayDVDID(rawNumber),
		Title:            javbusTitle(text),
		ReleaseDate:      fanzaParseDate(fields["発売日"]),
		RuntimeMins:      fanzaParseRuntime(fields["収録時間"]),
		MakerName:        fields["メーカー"],
		LabelName:        fields["レーベル"],
		SeriesName:       fields["シリーズ"],
		CategoryNames:    nonNilStringSlice(javbusGenres(text)),
		ActorNames:       nonNilStringSlice(javbusActors(text)),
		CoverURL:         coverURL,
		CoverThumbURL:    c.javbusThumbURL(coverURL),
		SampleImageURLs:  c.absoluteURLs(javbusSampleImages(text)),
		RawData:          rawData,
		FetchedAt:        time.Now().UTC(),
	}
}

func (c *JavBusClient) convertSearchResults(searchURL, keyword string, raw []byte) []MovieSearchCandidate {
	text := string(raw)
	linkRegex := regexp.MustCompile(`(?is)<a[^>]+class=["'][^"']*\bmovie-box\b[^"']*["'][^>]+href=["']([^"']+)["'][^>]*>(.*?)</a>`)
	candidates := []MovieSearchCandidate{}
	for _, match := range linkRegex.FindAllStringSubmatch(text, -1) {
		if len(match) != 3 {
			continue
		}
		sourceURL := c.absoluteURL(html.UnescapeString(strings.TrimSpace(match[1])))
		sourceMovieID := c.normalizeMovieID(sourceURL)
		block := match[2]
		rawNumber := firstNonEmpty(javbusSearchNumber(block), sourceMovieID)
		rawData, _ := json.Marshal(map[string]any{
			"search_url": searchURL,
			"keyword":    keyword,
			"source_url": sourceURL,
		})
		candidates = append(candidates, MovieSearchCandidate{
			Source:           javbusSourceName,
			SourceMovieID:    sourceMovieID,
			SourceURL:        sourceURL,
			RawNumber:        rawNumber,
			NormalizedNumber: normalizeMovieNumber(rawNumber),
			DisplayNumber:    displayDVDID(rawNumber),
			Title:            javbusSearchTitle(block),
			ReleaseDate:      fanzaParseDate(javbusSearchDate(block, 2)),
			CoverURL:         c.javbusCoverURL(c.absoluteURL(javbusFirstImage(block))),
			Confidence:       javbusSearchConfidence(keyword, rawNumber),
			RawData:          rawData,
		})
	}
	return candidates
}

func (c *JavBusClient) absoluteURL(raw string) string {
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

func (c *JavBusClient) absoluteURLs(rawItems []string) []string {
	items := []string{}
	seen := map[string]struct{}{}
	for _, raw := range rawItems {
		item := c.absoluteURL(raw)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		items = append(items, item)
	}
	return items
}

func (c *JavBusClient) javbusCoverURL(raw string) string {
	return regexp.MustCompile(`(?i)/thumbs?/([a-z\d]+)(?:_b)?\.(jpg|png)`).ReplaceAllString(raw, "/cover/${1}_b.${2}")
}

func (c *JavBusClient) javbusThumbURL(raw string) string {
	return regexp.MustCompile(`(?i)/cover/([a-z\d]+)(?:_b)?\.(jpg|png)`).ReplaceAllString(raw, "/thumbs/${1}.${2}")
}

func javbusDetailFields(text string) map[string]string {
	fields := map[string]string{}
	rowRegex := regexp.MustCompile(`(?is)<p[^>]*>\s*<span[^>]*>\s*([^<]+?)\s*</span>(.*?)</p>`)
	for _, match := range rowRegex.FindAllStringSubmatch(text, -1) {
		if len(match) != 3 {
			continue
		}
		key := strings.TrimSuffix(javbusCleanHTML(match[1]), ":")
		value := javbusCleanHTML(match[2])
		if key != "" && value != "" {
			fields[key] = value
		}
	}
	return fields
}

func javbusCleanHTML(value string) string {
	value = regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	value = strings.Join(strings.Fields(value), " ")
	return strings.TrimSpace(value)
}

func javbusTitle(text string) string {
	if title := regexp.MustCompile(`(?is)<a[^>]+class=["'][^"']*\bbigImage\b[^"']*["'][^>]*>.*?<img[^>]+title=["']([^"']+)["']`).FindStringSubmatch(text); len(title) == 2 {
		return html.UnescapeString(strings.TrimSpace(title[1]))
	}
	return ""
}

func javbusBigImageHref(text string) string {
	if match := regexp.MustCompile(`(?is)<a[^>]+class=["'][^"']*\bbigImage\b[^"']*["'][^>]+href=["']([^"']+)["']`).FindStringSubmatch(text); len(match) == 2 {
		return html.UnescapeString(strings.TrimSpace(match[1]))
	}
	return ""
}

func javbusBigImageSrc(text string) string {
	if match := regexp.MustCompile(`(?is)<a[^>]+class=["'][^"']*\bbigImage\b[^"']*["'][^>]*>.*?<img[^>]+src=["']([^"']+)["']`).FindStringSubmatch(text); len(match) == 2 {
		return html.UnescapeString(strings.TrimSpace(match[1]))
	}
	return ""
}

func javbusGenres(text string) []string {
	return javbusRepeatedLinkText(text, `(?is)<span[^>]+class=["'][^"']*\bgenre\b[^"']*["'][^>]*>(.*?)</span>`)
}

func javbusActors(text string) []string {
	blocks := regexp.MustCompile(`(?is)<div[^>]+class=["'][^"']*\bstar-name\b[^"']*["'][^>]*>(.*?)</div>`).FindAllStringSubmatch(text, -1)
	items := []string{}
	for _, block := range blocks {
		if len(block) != 2 {
			continue
		}
		if match := regexp.MustCompile(`(?is)<a[^>]+title=["']([^"']+)["']`).FindStringSubmatch(block[1]); len(match) == 2 {
			items = append(items, html.UnescapeString(strings.TrimSpace(match[1])))
			continue
		}
		if value := javbusCleanHTML(block[1]); value != "" {
			items = append(items, value)
		}
	}
	return items
}

func javbusRepeatedLinkText(text, blockPattern string) []string {
	items := []string{}
	blocks := regexp.MustCompile(blockPattern).FindAllStringSubmatch(text, -1)
	for _, block := range blocks {
		if len(block) != 2 {
			continue
		}
		value := javbusCleanHTML(block[1])
		if value != "" {
			items = append(items, value)
		}
	}
	return items
}

func javbusSampleImages(text string) []string {
	items := []string{}
	blocks := regexp.MustCompile(`(?is)<div[^>]+id=["']sample-waterfall["'][^>]*>(.*?)</div>`).FindAllStringSubmatch(text, -1)
	for _, block := range blocks {
		if len(block) != 2 {
			continue
		}
		for _, match := range regexp.MustCompile(`(?is)<a[^>]+href=["']([^"']+)["']`).FindAllStringSubmatch(block[1], -1) {
			if len(match) == 2 {
				items = append(items, html.UnescapeString(strings.TrimSpace(match[1])))
			}
		}
	}
	return items
}

func javbusFirstImage(text string) string {
	if match := regexp.MustCompile(`(?is)<img[^>]+src=["']([^"']+)["']`).FindStringSubmatch(text); len(match) == 2 {
		return html.UnescapeString(strings.TrimSpace(match[1]))
	}
	return ""
}

func javbusSearchNumber(text string) string {
	return javbusSearchDate(text, 1)
}

func javbusSearchDate(text string, index int) string {
	matches := regexp.MustCompile(`(?is)<date[^>]*>(.*?)</date>`).FindAllStringSubmatch(text, -1)
	if index <= 0 || index > len(matches) || len(matches[index-1]) != 2 {
		return ""
	}
	return javbusCleanHTML(matches[index-1][1])
}

func javbusSearchTitle(text string) string {
	span := regexp.MustCompile(`(?is)<span[^>]*>(.*?)</span>`).FindStringSubmatch(text)
	if len(span) != 2 {
		return javbusCleanHTML(text)
	}
	cleaned := regexp.MustCompile(`(?is)<date[^>]*>.*?</date>`).ReplaceAllString(span[1], "")
	return javbusCleanHTML(cleaned)
}

func javbusSearchConfidence(keyword, rawNumber string) float64 {
	if normalizeMovieNumber(keyword) == normalizeMovieNumber(rawNumber) {
		return 0.9
	}
	return 0.7
}

func javbusIsAgeVerificationPage(text string) bool {
	lowered := strings.ToLower(text)
	return strings.Contains(lowered, "age verification javbus") ||
		strings.Contains(lowered, "driver-verify") ||
		strings.Contains(lowered, "verifycode")
}
