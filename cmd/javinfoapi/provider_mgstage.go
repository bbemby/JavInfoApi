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

type MGStageClient struct {
	baseURL    string
	httpClient *http.Client
}

func NewMGStageClient() *MGStageClient {
	return NewMGStageClientWithBaseURL("https://www.mgstage.com/")
}

func NewMGStageClientWithBaseURL(baseURL string) *MGStageClient {
	return &MGStageClient{
		baseURL:    strings.TrimRight(baseURL, "/") + "/",
		httpClient: newSourceHTTPClient(30 * time.Second),
	}
}

func (c *MGStageClient) Source() string { return mgstageSourceName }

func (c *MGStageClient) FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error) {
	sourceMovieID = c.normalizeMovieID(sourceMovieID)
	if sourceMovieID == "" {
		return MovieDetail{}, fmt.Errorf("source_movie_id is required")
	}
	detailURL := c.baseURL + "product/product_detail/" + url.PathEscape(sourceMovieID) + "/"
	body, err := c.get(ctx, detailURL)
	if err != nil {
		return MovieDetail{}, err
	}
	return c.convertDetail(sourceMovieID, detailURL, body), nil
}

func (c *MGStageClient) SearchMovie(ctx context.Context, keyword string) ([]MovieSearchCandidate, error) {
	keyword = strings.TrimSpace(movieDetailSearchKeyword(keyword))
	if keyword == "" {
		return nil, nil
	}
	searchURL := c.baseURL + "search/cSearch.php?search_word=" + url.QueryEscape(keyword)
	body, err := c.get(ctx, searchURL)
	if err != nil {
		return nil, err
	}
	return c.convertSearchResults(searchURL, keyword, body), nil
}

func (c *MGStageClient) normalizeMovieID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if parsed, err := url.Parse(id); err == nil && parsed.Host != "" {
		id = path.Base(strings.TrimRight(parsed.Path, "/"))
	}
	return displayDVDID(id)
}

func (c *MGStageClient) get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "curl/8.7.1")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "ja,en-US;q=0.9,en;q=0.8")
	req.AddCookie(&http.Cookie{Name: "adc", Value: "1"})
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("mgstage request failed: %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, avbaseMaxResponseBytes+1))
}

func (c *MGStageClient) convertDetail(sourceMovieID, detailURL string, raw []byte) MovieDetail {
	text := string(raw)
	fields := mgstageDetailFields(text)
	rawNumber := firstNonEmpty(fields["品番"], sourceMovieID)
	coverURL := c.absoluteURL(firstNonEmpty(
		mgstageElementAttrByID(text, "EnlargeImage", "href"),
		mgstageElementAttrByID(text, "EnlargeImage", "src"),
		mgstageFirstImage(text),
	))
	sampleImages := c.absoluteURLs(mgstageSampleImages(text))
	rawData, _ := json.Marshal(map[string]any{
		"source_url": detailURL,
		"fields":     fields,
	})
	return MovieDetail{
		Source:           mgstageSourceName,
		SourceMovieID:    sourceMovieID,
		SourceURL:        detailURL,
		RawNumber:        rawNumber,
		NormalizedNumber: normalizeMovieNumber(rawNumber),
		DisplayNumber:    displayDVDID(rawNumber),
		Title:            mgstageTitle(text),
		ReleaseDate:      fanzaParseDate(firstNonEmpty(fields["配信開始日"], fields["商品発売日"], fields["発売日"])),
		RuntimeMins:      fanzaParseRuntime(fields["収録時間"]),
		MakerName:        fields["メーカー"],
		LabelName:        fields["レーベル"],
		SeriesName:       fields["シリーズ"],
		CategoryNames:    nonNilStringSlice(mgstageLinkedOrSplitList(fields["ジャンル"])),
		ActorNames:       nonNilStringSlice(mgstageLinkedOrSplitList(fields["出演"])),
		Summary:          mgstageMetaContent(text, "og:description"),
		CoverURL:         coverURL,
		CoverThumbURL:    c.absoluteURL(mgstageFirstImage(text)),
		SampleImageURLs:  sampleImages,
		RawData:          rawData,
		FetchedAt:        time.Now().UTC(),
	}
}

func (c *MGStageClient) convertSearchResults(searchURL, keyword string, raw []byte) []MovieSearchCandidate {
	text := string(raw)
	linkRegex := regexp.MustCompile(`(?is)<a[^>]+href=["']([^"']*/product/product_detail/([^/"']+)/?[^"']*)["'][^>]*>(.*?)</a>`)
	seen := map[string]struct{}{}
	candidates := []MovieSearchCandidate{}
	for _, match := range linkRegex.FindAllStringSubmatch(text, -1) {
		if len(match) != 4 {
			continue
		}
		sourceMovieID := c.normalizeMovieID(match[2])
		if sourceMovieID == "" {
			continue
		}
		if _, ok := seen[sourceMovieID]; ok {
			continue
		}
		seen[sourceMovieID] = struct{}{}
		href := html.UnescapeString(strings.TrimSpace(match[1]))
		block := match[3]
		rawNumber := sourceMovieID
		rawData, _ := json.Marshal(map[string]any{
			"search_url": searchURL,
			"keyword":    keyword,
			"source_url": c.absoluteURL(href),
		})
		candidates = append(candidates, MovieSearchCandidate{
			Source:           mgstageSourceName,
			SourceMovieID:    sourceMovieID,
			SourceURL:        c.absoluteURL(href),
			RawNumber:        rawNumber,
			NormalizedNumber: normalizeMovieNumber(rawNumber),
			DisplayNumber:    displayDVDID(rawNumber),
			Title:            firstNonEmpty(mgstageImageAlt(block), mgstageCleanHTML(block)),
			CoverURL:         c.absoluteURL(mgstageImageSrc(block)),
			Confidence:       mgstageSearchConfidence(keyword, rawNumber),
			RawData:          rawData,
		})
	}
	return candidates
}

func (c *MGStageClient) absoluteURL(raw string) string {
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

func (c *MGStageClient) absoluteURLs(rawItems []string) []string {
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

func mgstageDetailFields(text string) map[string]string {
	fields := map[string]string{}
	rowRegex := regexp.MustCompile(`(?is)<tr[^>]*>\s*<th[^>]*>(.*?)</th>\s*<td[^>]*>(.*?)</td>`)
	for _, match := range rowRegex.FindAllStringSubmatch(text, -1) {
		if len(match) != 3 {
			continue
		}
		key := strings.TrimSuffix(mgstageCleanHTML(match[1]), "：")
		value := mgstageCleanHTML(match[2])
		if key != "" && value != "" {
			fields[key] = value
		}
	}
	return fields
}

func mgstageCleanHTML(value string) string {
	value = regexp.MustCompile(`(?is)<script.*?</script>`).ReplaceAllString(value, " ")
	value = regexp.MustCompile(`(?is)<style.*?</style>`).ReplaceAllString(value, " ")
	value = regexp.MustCompile(`(?i)<br\s*/?>`).ReplaceAllString(value, " ")
	value = regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	return strings.Join(strings.Fields(value), " ")
}

func mgstageTitle(text string) string {
	for _, pattern := range []string{
		`(?is)<h1[^>]+class=["'][^"']*\btag\b[^"']*["'][^>]*>(.*?)</h1>`,
		`(?is)<[^>]+id=["']center_column["'][^>]*>.*?<h1[^>]*>(.*?)</h1>`,
		`(?is)<h1[^>]*>(.*?)</h1>`,
		`(?is)<meta[^>]+property=["']og:title["'][^>]+content=["']([^"']+)["']`,
		`(?is)<title[^>]*>(.*?)</title>`,
	} {
		for _, matches := range regexp.MustCompile(pattern).FindAllStringSubmatch(text, -1) {
			if len(matches) != 2 {
				continue
			}
			title := strings.TrimSuffix(mgstageCleanHTML(matches[1]), "：MGS動画")
			title = strings.TrimSpace(title)
			if title != "" {
				return title
			}
		}
	}
	return ""
}

func mgstageMetaContent(text, property string) string {
	pattern := fmt.Sprintf(`(?is)<meta[^>]+property=["']%s["'][^>]+content=["']([^"']*)["']`, regexp.QuoteMeta(property))
	matches := regexp.MustCompile(pattern).FindStringSubmatch(text)
	if len(matches) == 2 {
		return mgstageCleanHTML(matches[1])
	}
	return ""
}

func mgstageElementAttrByID(text, id, attr string) string {
	pattern := fmt.Sprintf(`(?is)<[^>]+id=["']%s["'][^>]+%s=["']([^"']+)["']`, regexp.QuoteMeta(id), regexp.QuoteMeta(attr))
	matches := regexp.MustCompile(pattern).FindStringSubmatch(text)
	if len(matches) == 2 {
		return html.UnescapeString(strings.TrimSpace(matches[1]))
	}
	return ""
}

func mgstageFirstImage(text string) string {
	matches := regexp.MustCompile(`(?is)<img[^>]+src=["']([^"']+)["']`).FindStringSubmatch(text)
	if len(matches) == 2 {
		return html.UnescapeString(strings.TrimSpace(matches[1]))
	}
	return ""
}

func mgstageImageSrc(text string) string {
	return mgstageFirstImage(text)
}

func mgstageImageAlt(text string) string {
	matches := regexp.MustCompile(`(?is)<img[^>]+alt=["']([^"']+)["']`).FindStringSubmatch(text)
	if len(matches) == 2 {
		return mgstageCleanHTML(matches[1])
	}
	return ""
}

func mgstageSampleImages(text string) []string {
	sampleBlock := regexp.MustCompile(`(?is)<[^>]+id=["']sample-photo["'][^>]*>(.*?)</(?:div|dl)>`).FindStringSubmatch(text)
	if len(sampleBlock) != 2 {
		return nil
	}
	matches := regexp.MustCompile(`(?is)<a[^>]+href=["']([^"']+)["']`).FindAllStringSubmatch(sampleBlock[1], -1)
	items := []string{}
	for _, match := range matches {
		if len(match) == 2 {
			items = append(items, html.UnescapeString(strings.TrimSpace(match[1])))
		}
	}
	return items
}

func mgstageLinkedOrSplitList(raw string) []string {
	return fanzaSplitList(raw)
}

func mgstageSearchConfidence(keyword, rawNumber string) float64 {
	if normalizeMovieNumber(keyword) == normalizeMovieNumber(rawNumber) {
		return 0.95
	}
	return 0.70
}
