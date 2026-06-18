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

type Jav321Client struct {
	baseURL    string
	httpClient *http.Client
}

func NewJav321Client() *Jav321Client {
	return NewJav321ClientWithBaseURL("https://www.jav321.com/")
}

func NewJav321ClientWithBaseURL(baseURL string) *Jav321Client {
	return &Jav321Client{
		baseURL:    strings.TrimRight(baseURL, "/") + "/",
		httpClient: newSourceHTTPClient(30 * time.Second),
	}
}

func (c *Jav321Client) Source() string { return jav321SourceName }

func (c *Jav321Client) FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error) {
	originalSourceMovieID := strings.TrimSpace(sourceMovieID)
	sourceMovieID = c.normalizeMovieID(sourceMovieID)
	if sourceMovieID == "" {
		return MovieDetail{}, fmt.Errorf("source_movie_id is required")
	}
	detailURL := c.baseURL + "video/" + url.PathEscape(sourceMovieID)
	body, finalURL, err := c.get(ctx, http.MethodGet, detailURL, nil)
	if err != nil {
		if strings.Contains(err.Error(), "404") && strings.Contains(originalSourceMovieID, "-") {
			return c.fetchMovieDetailViaSearch(ctx, originalSourceMovieID)
		}
		return MovieDetail{}, err
	}
	detail := c.convertDetail(sourceMovieID, finalURL, body)
	if detail.Title == "" && detail.CoverURL == "" && detail.CoverThumbURL == "" {
		return MovieDetail{}, fmt.Errorf("jav321 detail page did not contain movie data")
	}
	return detail, nil
}

func (c *Jav321Client) fetchMovieDetailViaSearch(ctx context.Context, keyword string) (MovieDetail, error) {
	form := url.Values{}
	form.Set("sn", displayDVDID(keyword))
	body, finalURL, err := c.get(ctx, http.MethodPost, c.baseURL+"search", strings.NewReader(form.Encode()))
	if err != nil {
		return MovieDetail{}, err
	}
	sourceMovieID := c.normalizeMovieID(finalURL)
	detail := c.convertDetail(sourceMovieID, finalURL, body)
	if detail.Title == "" && detail.CoverURL == "" && detail.CoverThumbURL == "" {
		return MovieDetail{}, fmt.Errorf("jav321 search fallback did not contain movie data")
	}
	return detail, nil
}

func (c *Jav321Client) SearchMovie(ctx context.Context, keyword string) ([]MovieSearchCandidate, error) {
	keyword = strings.TrimSpace(movieDetailSearchKeyword(keyword))
	if keyword == "" {
		return nil, nil
	}
	form := url.Values{}
	form.Set("sn", keyword)
	body, finalURL, err := c.get(ctx, http.MethodPost, c.baseURL+"search", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	finalPath := ""
	if parsed, err := url.Parse(finalURL); err == nil {
		finalPath = parsed.Path
	}
	if strings.HasPrefix(finalPath, "/video/") {
		sourceMovieID := c.normalizeMovieID(finalURL)
		detail := c.convertDetail(sourceMovieID, finalURL, body)
		return []MovieSearchCandidate{jav321CandidateFromDetail(keyword, detail)}, nil
	}
	return c.convertSearchResults(finalURL, keyword, body), nil
}

func (c *Jav321Client) normalizeMovieID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if parsed, err := url.Parse(id); err == nil && parsed.Host != "" {
		id = path.Base(strings.TrimRight(parsed.Path, "/"))
	}
	return strings.ToLower(strings.ReplaceAll(id, "-", ""))
}

func (c *Jav321Client) get(ctx context.Context, method, rawURL string, body io.Reader) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X) AppleWebKit/537.36 Chrome/124 Safari/537.36")
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Accept-Language", "ja,en-US;q=0.9,en;q=0.8")
	req.Header.Set("Referer", c.baseURL)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.Request.URL.String(), fmt.Errorf("jav321 request failed: %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, avbaseMaxResponseBytes+1))
	return raw, resp.Request.URL.String(), err
}

func (c *Jav321Client) convertDetail(sourceMovieID, detailURL string, raw []byte) MovieDetail {
	text := string(raw)
	fields := jav321DetailFields(text)
	rawNumber := firstNonEmpty(fields["品番"], displayDVDID(sourceMovieID))
	images := c.absoluteURLs(jav321SnapshotImages(text))
	coverURL := ""
	samples := []string{}
	if len(images) > 0 {
		coverURL = images[0]
		samples = images[1:]
	}
	thumbURL := c.absoluteURL(jav321ThumbImage(text))
	rawData, _ := json.Marshal(map[string]any{
		"source_url": detailURL,
		"fields":     fields,
	})
	return MovieDetail{
		Source:           jav321SourceName,
		SourceMovieID:    sourceMovieID,
		SourceURL:        detailURL,
		RawNumber:        rawNumber,
		NormalizedNumber: normalizeMovieNumber(rawNumber),
		DisplayNumber:    displayDVDID(rawNumber),
		Title:            jav321Title(text),
		ReleaseDate:      fanzaParseDate(firstNonEmpty(fields["配信開始日"], fields["発売日"])),
		RuntimeMins:      fanzaParseRuntime(fields["収録時間"]),
		MakerName:        fields["メーカー"],
		LabelName:        fields["レーベル"],
		SeriesName:       fields["シリーズ"],
		CategoryNames:    nonNilStringSlice(jav321ListField(text, "ジャンル")),
		ActorNames:       nonNilStringSlice(jav321ListField(text, "出演者")),
		CoverURL:         coverURL,
		CoverThumbURL:    thumbURL,
		SampleImageURLs:  samples,
		SampleMovieURL:   jav321SampleMovie(text),
		RawData:          rawData,
		FetchedAt:        time.Now().UTC(),
	}
}

func (c *Jav321Client) convertSearchResults(searchURL, keyword string, raw []byte) []MovieSearchCandidate {
	text := string(raw)
	linkRegex := regexp.MustCompile(`(?is)<a[^>]+href=["']([^"']*/video/([^/"']+))["'][^>]*>(.*?)</a>`)
	seen := map[string]struct{}{}
	candidates := []MovieSearchCandidate{}
	for _, match := range linkRegex.FindAllStringSubmatch(text, -1) {
		if len(match) != 4 {
			continue
		}
		sourceMovieID := c.normalizeMovieID(match[2])
		if _, ok := seen[sourceMovieID]; ok {
			continue
		}
		seen[sourceMovieID] = struct{}{}
		rawNumber := displayDVDID(sourceMovieID)
		candidates = append(candidates, MovieSearchCandidate{
			Source:           jav321SourceName,
			SourceMovieID:    sourceMovieID,
			SourceURL:        c.absoluteURL(html.UnescapeString(match[1])),
			RawNumber:        rawNumber,
			NormalizedNumber: normalizeMovieNumber(rawNumber),
			DisplayNumber:    displayDVDID(rawNumber),
			Title:            jav321CleanHTML(match[3]),
			CoverURL:         c.absoluteURL(jav321FirstImage(match[3])),
			Confidence:       jav321SearchConfidence(keyword, rawNumber),
		})
	}
	return candidates
}

func (c *Jav321Client) absoluteURL(raw string) string {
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

func (c *Jav321Client) absoluteURLs(rawItems []string) []string {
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

func jav321CandidateFromDetail(keyword string, detail MovieDetail) MovieSearchCandidate {
	return MovieSearchCandidate{
		Source:           jav321SourceName,
		SourceMovieID:    detail.SourceMovieID,
		SourceURL:        detail.SourceURL,
		RawNumber:        detail.RawNumber,
		NormalizedNumber: detail.NormalizedNumber,
		DisplayNumber:    detail.DisplayNumber,
		Title:            detail.Title,
		ReleaseDate:      detail.ReleaseDate,
		CoverURL:         firstNonEmpty(detail.CoverThumbURL, detail.CoverURL),
		Confidence:       jav321SearchConfidence(keyword, detail.RawNumber),
		RawData:          detail.RawData,
	}
}

func jav321DetailFields(text string) map[string]string {
	fields := map[string]string{}
	rowRegex := regexp.MustCompile(`(?is)<b[^>]*>\s*([^<]+?)\s*</b>\s*:\s*(.*?)(?:<br\s*/?>|</div>)`)
	for _, match := range rowRegex.FindAllStringSubmatch(text, -1) {
		if len(match) != 3 {
			continue
		}
		key := jav321CleanHTML(match[1])
		value := jav321CleanHTML(match[2])
		if key != "" && value != "" {
			fields[key] = value
		}
	}
	return fields
}

func jav321CleanHTML(value string) string {
	value = regexp.MustCompile(`(?is)<small[^>]*>.*?</small>`).ReplaceAllString(value, " ")
	value = regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	value = strings.Join(strings.Fields(value), " ")
	return strings.TrimSpace(value)
}

func jav321Title(text string) string {
	if match := regexp.MustCompile(`(?is)<div[^>]+class=["'][^"']*\bpanel-heading\b[^"']*["'][^>]*>\s*<h3[^>]*>(.*?)</h3>`).FindStringSubmatch(text); len(match) == 2 {
		return jav321CleanHTML(match[1])
	}
	return ""
}

func jav321ThumbImage(text string) string {
	if match := regexp.MustCompile(`(?is)<div[^>]+class=["'][^"']*\bcol-md-3\b[^"']*["'][^>]*>\s*<img[^>]+src=["']([^"']+)["']`).FindStringSubmatch(text); len(match) == 2 {
		return html.UnescapeString(strings.TrimSpace(match[1]))
	}
	return ""
}

func jav321SnapshotImages(text string) []string {
	items := []string{}
	snapshotRegex := regexp.MustCompile(`(?is)<a[^>]+href=["'][^"']*/snapshot/[^"']+["'][^>]*>\s*<img[^>]+src=["']([^"']+)["']`)
	for _, match := range snapshotRegex.FindAllStringSubmatch(text, -1) {
		if len(match) == 2 {
			items = append(items, html.UnescapeString(strings.TrimSpace(match[1])))
		}
	}
	return items
}

func jav321ListField(text, label string) []string {
	blockRegex := regexp.MustCompile(`(?is)<b[^>]*>\s*` + regexp.QuoteMeta(label) + `\s*</b>\s*:\s*(.*?)(?:<br\s*/?>|</div>)`)
	match := blockRegex.FindStringSubmatch(text)
	if len(match) != 2 {
		return nil
	}
	items := []string{}
	for _, link := range regexp.MustCompile(`(?is)<a[^>]*>(.*?)</a>`).FindAllStringSubmatch(match[1], -1) {
		if len(link) == 2 {
			if value := jav321CleanHTML(link[1]); value != "" {
				items = append(items, value)
			}
		}
	}
	if len(items) == 0 {
		if value := jav321CleanHTML(match[1]); value != "" {
			items = append(items, value)
		}
	}
	return items
}

func jav321SampleMovie(text string) string {
	if match := regexp.MustCompile(`(?is)<video[^>]*>.*?<source[^>]+src=["']([^"']+)["']`).FindStringSubmatch(text); len(match) == 2 {
		return strings.ReplaceAll(strings.ReplaceAll(html.UnescapeString(strings.TrimSpace(match[1])), "awscc3001.r18.com", "cc3001.dmm.co.jp"), "cc3001.r18.com", "cc3001.dmm.co.jp")
	}
	return ""
}

func jav321FirstImage(text string) string {
	if match := regexp.MustCompile(`(?is)<img[^>]+(?:src|data-original)=["']([^"']+)["']`).FindStringSubmatch(text); len(match) == 2 {
		return html.UnescapeString(strings.TrimSpace(match[1]))
	}
	return ""
}

func jav321SearchConfidence(keyword, rawNumber string) float64 {
	if normalizeMovieNumber(keyword) == normalizeMovieNumber(rawNumber) {
		return 0.9
	}
	return 0.68
}
