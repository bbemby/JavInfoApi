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
	"time"
)

const fanzaSourceName = "fanza"

type FANZAClient struct {
	baseURL    string
	httpClient *http.Client
}

func NewFANZAClient() *FANZAClient {
	return NewFANZAClientWithBaseURL("https://www.dmm.co.jp/")
}

func NewFANZAClientWithBaseURL(baseURL string) *FANZAClient {
	return &FANZAClient{
		baseURL:    strings.TrimRight(baseURL, "/") + "/",
		httpClient: newSourceHTTPClient(30 * time.Second),
	}
}

func (c *FANZAClient) Source() string { return fanzaSourceName }

func (c *FANZAClient) FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error) {
	sourceMovieID = c.normalizeMovieID(sourceMovieID)
	if sourceMovieID == "" {
		return MovieDetail{}, fmt.Errorf("source_movie_id is required")
	}
	detailURL := c.baseURL + "mono/dvd/-/detail/=/cid=" + url.PathEscape(sourceMovieID) + "/"
	body, err := c.get(ctx, detailURL)
	if err != nil {
		return MovieDetail{}, err
	}
	return c.convertMonoDetail(sourceMovieID, detailURL, body), nil
}

func (c *FANZAClient) SearchMovie(ctx context.Context, keyword string) ([]MovieSearchCandidate, error) {
	keywords := fanzaSearchKeywords(keyword)
	var lastErr error
	for _, candidateKeyword := range keywords {
		searchURL := c.baseURL + "mono/dvd/-/search/=/searchstr=" + url.PathEscape(candidateKeyword) + "/limit=120/sort=date/"
		body, err := c.get(ctx, searchURL)
		if err != nil {
			lastErr = err
			continue
		}
		candidates := c.convertSearchResults(searchURL, candidateKeyword, body)
		if len(candidates) > 0 {
			return candidates, nil
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

func (c *FANZAClient) normalizeMovieID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if parsed, err := url.Parse(id); err == nil && parsed.Host != "" {
		if cid := fanzaCIDFromURL(parsed); cid != "" {
			return strings.ToLower(cid)
		}
	}
	return strings.ToLower(id)
}

func (c *FANZAClient) get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X) AppleWebKit/537.36 Chrome/124 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/json")
	req.Header.Set("Accept-Language", "ja,en-US;q=0.9,en;q=0.8")
	req.AddCookie(&http.Cookie{Name: "age_check_done", Value: "1"})
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fanza request failed: %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, avbaseMaxResponseBytes+1))
}

func (c *FANZAClient) convertMonoDetail(sourceMovieID, detailURL string, raw []byte) MovieDetail {
	text := string(raw)
	fields := fanzaDetailFields(text)
	rawNumber := fanzaParseNumber(firstNonEmpty(fields["品番"], fields["品番："], sourceMovieID))
	title := firstNonEmpty(fanzaTitle(text), strings.TrimSpace(fields["タイトル"]))
	releaseDate := fanzaParseDate(firstNonEmpty(fields["発売日"], fields["配信開始日"], fields["配信日"]))
	runtimeMins := fanzaParseRuntime(fields["収録時間"])
	categories := nonNilStringSlice(fanzaSplitList(fields["ジャンル"]))
	actors := nonNilStringSlice(fanzaSplitList(fields["出演者"]))
	coverURL := firstNonEmpty(fanzaMetaContent(text, "og:image"), fanzaFirstImage(text))
	coverThumbURL := firstNonEmpty(fanzaDMMThumbURL(coverURL), coverURL)
	sampleImageURLs := c.absoluteURLs(fanzaSampleImages(text))
	rawData, _ := json.Marshal(map[string]any{
		"source_url": detailURL,
		"fields":     fields,
	})
	return MovieDetail{
		Source:           fanzaSourceName,
		SourceMovieID:    sourceMovieID,
		SourceURL:        detailURL,
		RawNumber:        rawNumber,
		NormalizedNumber: normalizeMovieNumber(rawNumber),
		DisplayNumber:    displayDVDID(rawNumber),
		Title:            title,
		ReleaseDate:      releaseDate,
		RuntimeMins:      runtimeMins,
		MakerName:        fields["メーカー"],
		LabelName:        fields["レーベル"],
		SeriesName:       fields["シリーズ"],
		CategoryNames:    categories,
		ActorNames:       actors,
		Summary:          fanzaMetaContent(text, "og:description"),
		CoverURL:         coverURL,
		CoverThumbURL:    coverThumbURL,
		SampleImageURLs:  sampleImageURLs,
		SampleMovieURL:   fanzaSampleMovie(text),
		Score:            fanzaReviewScore(text),
		RawData:          rawData,
		FetchedAt:        time.Now().UTC(),
	}
}

func fanzaDMMThumbURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	re := regexp.MustCompile(`(?i)p[lL]\.jpg($|\?)`)
	if !re.MatchString(raw) {
		return ""
	}
	return re.ReplaceAllString(raw, "ps.jpg$1")
}

func (c *FANZAClient) convertSearchResults(searchURL, keyword string, raw []byte) []MovieSearchCandidate {
	text := string(raw)
	linkRegex := regexp.MustCompile(`(?is)<a[^>]+href=["']([^"']+/detail/=/cid=([^/"']+)/[^"']*)["'][^>]*>(.*?)</a>`)
	seen := map[string]struct{}{}
	var candidates []MovieSearchCandidate
	for _, match := range linkRegex.FindAllStringSubmatch(text, -1) {
		if len(match) != 4 {
			continue
		}
		sourceMovieID := strings.ToLower(match[2])
		if _, ok := seen[sourceMovieID]; ok {
			continue
		}
		seen[sourceMovieID] = struct{}{}
		href := html.UnescapeString(strings.TrimSpace(match[1]))
		sourceURL := c.absoluteURL(href)
		block := match[3]
		alt := fanzaImageAlt(block)
		rawNumber := firstNonEmpty(fanzaNumberFromText(alt), fanzaParseNumber(sourceMovieID))
		title := strings.TrimSpace(strings.TrimPrefix(alt, rawNumber))
		coverURL := c.absoluteURL(fanzaFirstImage(block))
		releaseDate := fanzaParseDate(fanzaSearchReleaseDateAround(text, match[0]))
		rawData, _ := json.Marshal(map[string]any{
			"search_url": searchURL,
			"keyword":    keyword,
			"source_url": sourceURL,
		})
		candidates = append(candidates, MovieSearchCandidate{
			Source:           fanzaSourceName,
			SourceMovieID:    sourceMovieID,
			SourceURL:        sourceURL,
			RawNumber:        rawNumber,
			NormalizedNumber: normalizeMovieNumber(rawNumber),
			DisplayNumber:    displayDVDID(rawNumber),
			Title:            title,
			ReleaseDate:      releaseDate,
			CoverURL:         coverURL,
			Confidence:       fanzaSearchConfidence(keyword, rawNumber),
			RawData:          rawData,
		})
	}
	return candidates
}

func (c *FANZAClient) absoluteURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "//") {
		return "https:" + raw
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

func (c *FANZAClient) absoluteURLs(rawItems []string) []string {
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

func fanzaSearchKeywords(keyword string) []string {
	normalized := normalizeMovieNumber(keyword)
	if normalized == "" {
		return nil
	}
	keywords := []string{normalized}
	if strings.Contains(keyword, "-") {
		display := displayDVDID(keyword)
		hyphenless := strings.Replace(display, "-", "00", 1)
		hyphenless = strings.ReplaceAll(hyphenless, "-", "")
		if hyphenless != "" && hyphenless != normalized {
			keywords = append([]string{hyphenless}, keywords...)
		}
	}
	seen := map[string]struct{}{}
	deduped := make([]string, 0, len(keywords))
	for _, item := range keywords {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		deduped = append(deduped, item)
	}
	return deduped
}

func fanzaImageAlt(text string) string {
	matches := regexp.MustCompile(`(?is)<img[^>]+alt=["']([^"']+)["']`).FindStringSubmatch(text)
	if len(matches) == 2 {
		return html.UnescapeString(strings.TrimSpace(matches[1]))
	}
	return ""
}

func fanzaNumberFromText(text string) string {
	matches := regexp.MustCompile(`(?i)([A-Z]+[- ]?[0-9][A-Z0-9-]*)`).FindStringSubmatch(text)
	if len(matches) == 2 {
		return displayDVDID(matches[1])
	}
	return ""
}

func fanzaSearchReleaseDateAround(text string, anchor string) string {
	idx := strings.Index(text, anchor)
	if idx < 0 {
		idx = 0
	}
	end := idx + len(anchor) + 400
	if end > len(text) {
		end = len(text)
	}
	window := text[idx:end]
	matches := regexp.MustCompile(`(?:発売日|配信日|貸出日)：\s*([0-9]{4}[/-][0-9]{2}[/-][0-9]{2})`).FindStringSubmatch(fanzaCleanHTML(window))
	if len(matches) == 2 {
		return matches[1]
	}
	return ""
}

func fanzaSearchConfidence(keyword, rawNumber string) float64 {
	if normalizeMovieNumber(keyword) == normalizeMovieNumber(rawNumber) {
		return 0.95
	}
	if normalizeMovieNumber(fanzaParseNumber(keyword)) == normalizeMovieNumber(rawNumber) {
		return 0.95
	}
	return 0.70
}

func fanzaCIDFromURL(parsed *url.URL) string {
	if id := parsed.Query().Get("id"); id != "" {
		return id
	}
	matches := regexp.MustCompile(`/cid=([^/]+)/`).FindStringSubmatch(parsed.Path)
	if len(matches) == 2 {
		return matches[1]
	}
	return ""
}

func fanzaDetailFields(text string) map[string]string {
	fields := map[string]string{}
	rowRegex := regexp.MustCompile(`(?is)<tr[^>]*>\s*<t[hd][^>]*>(.*?)</t[hd]>\s*<t[hd][^>]*>(.*?)</t[hd]>`)
	for _, match := range rowRegex.FindAllStringSubmatch(text, -1) {
		if len(match) != 3 {
			continue
		}
		key := fanzaCanonicalFieldKey(strings.TrimSuffix(fanzaCleanHTML(match[1]), "："))
		value := fanzaCleanHTML(match[2])
		if key != "" && value != "" {
			fields[key] = value
		}
	}
	return fields
}

func fanzaCanonicalFieldKey(key string) string {
	key = strings.TrimSpace(strings.TrimSuffix(key, "："))
	if key == "" {
		return ""
	}
	for _, known := range []string{
		"品番",
		"発売日",
		"配信開始日",
		"配信日",
		"収録時間",
		"メーカー",
		"レーベル",
		"シリーズ",
		"ジャンル",
		"出演者",
		"監督",
	} {
		if key == known || strings.HasSuffix(key, known) || strings.Contains(key, " "+known) {
			return known
		}
	}
	return key
}

func fanzaCleanHTML(value string) string {
	value = regexp.MustCompile(`(?is)<script.*?</script>`).ReplaceAllString(value, " ")
	value = regexp.MustCompile(`(?is)<style.*?</style>`).ReplaceAllString(value, " ")
	value = regexp.MustCompile(`(?i)<br\s*/?>`).ReplaceAllString(value, " ")
	value = regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	return strings.Join(strings.Fields(value), " ")
}

func fanzaTitle(text string) string {
	for _, pattern := range []string{
		`(?is)<h1[^>]*id=["']title["'][^>]*>(.*?)</h1>`,
		`(?is)<h1[^>]*>(.*?)</h1>`,
		`(?is)<title[^>]*>(.*?)</title>`,
	} {
		matches := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if len(matches) == 2 {
			return fanzaCleanHTML(matches[1])
		}
	}
	return ""
}

func fanzaMetaContent(text, property string) string {
	pattern := fmt.Sprintf(`(?is)<meta[^>]+property=["']%s["'][^>]+content=["']([^"']+)["']`, regexp.QuoteMeta(property))
	matches := regexp.MustCompile(pattern).FindStringSubmatch(text)
	if len(matches) == 2 {
		return html.UnescapeString(strings.TrimSpace(matches[1]))
	}
	return ""
}

func fanzaReviewScore(text string) *float64 {
	patterns := []string{
		`(?is)(?:&quot;|"|')review_star_avg(?:&quot;|"|')\s*:\s*(?:&quot;|"|')?([0-9]+(?:\.[0-9]+)?)`,
		`(?is)<p[^>]+class=["'][^"']*dcd-review__average__point[^"']*["'][^>]*>\s*([0-9]+(?:\.[0-9]+)?)\s*</p>`,
	}
	for _, pattern := range patterns {
		matches := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if len(matches) != 2 {
			continue
		}
		score, err := strconv.ParseFloat(matches[1], 64)
		if err != nil || score <= 0 {
			continue
		}
		return &score
	}
	return nil
}

func fanzaFirstImage(text string) string {
	matches := regexp.MustCompile(`(?is)<img[^>]+src=["']([^"']+)["']`).FindStringSubmatch(text)
	if len(matches) == 2 {
		return html.UnescapeString(strings.TrimSpace(matches[1]))
	}
	return ""
}

func fanzaSampleImages(text string) []string {
	items := []string{}
	seen := map[string]struct{}{}
	for _, match := range regexp.MustCompile(`(?is)<(?:a|img)[^>]+(?:href|src)=["']([^"']+)["']`).FindAllStringSubmatch(text, -1) {
		if len(match) != 2 {
			continue
		}
		raw := html.UnescapeString(strings.TrimSpace(match[1]))
		lower := strings.ToLower(raw)
		if !strings.Contains(lower, "pics.dmm.co.jp/") {
			continue
		}
		if !regexp.MustCompile(`(?i)(?:jp|js)-?[0-9]+\.jpg(?:$|\?)`).MatchString(lower) {
			continue
		}
		raw = fanzaSampleFullImageURL(raw)
		if _, ok := seen[raw]; ok {
			continue
		}
		seen[raw] = struct{}{}
		items = append(items, raw)
	}
	return items
}

func fanzaSampleFullImageURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	return regexp.MustCompile(`(?i)js(-?[0-9]+\.jpg(?:$|\?))`).ReplaceAllString(raw, "jp$1")
}

func fanzaSampleMovie(text string) string {
	for _, pattern := range []string{
		`(?is)["'](https?://[^"']+\.(?:mp4|m3u8)(?:\?[^"']*)?)["']`,
		`(?is)["'](//[^"']+\.(?:mp4|m3u8)(?:\?[^"']*)?)["']`,
	} {
		for _, match := range regexp.MustCompile(pattern).FindAllStringSubmatch(text, -1) {
			if len(match) != 2 {
				continue
			}
			raw := html.UnescapeString(strings.TrimSpace(match[1]))
			lower := strings.ToLower(raw)
			if strings.Contains(lower, "litevideo") || strings.Contains(lower, "freepv") || strings.Contains(lower, "sample") {
				if strings.HasPrefix(raw, "//") {
					return "https:" + raw
				}
				return raw
			}
		}
	}
	return ""
}

func fanzaParseDate(raw string) *time.Time {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "/", "-"))
	if raw == "" {
		return nil
	}
	if parsed, err := time.Parse("2006-01-02", raw); err == nil {
		return &parsed
	}
	return nil
}

func fanzaParseRuntime(raw string) *int {
	if matches := regexp.MustCompile(`^\s*([0-9]{1,2}):([0-9]{2})(?::([0-9]{2}))?\s*$`).FindStringSubmatch(raw); len(matches) == 4 {
		hours := 0
		minutes := 0
		if matches[3] != "" {
			hours, _ = strconv.Atoi(matches[1])
			minutes, _ = strconv.Atoi(matches[2])
		} else {
			minutes, _ = strconv.Atoi(matches[1])
		}
		total := hours*60 + minutes
		if total > 0 {
			return &total
		}
	}
	matches := regexp.MustCompile(`([0-9]+)`).FindStringSubmatch(raw)
	if len(matches) != 2 {
		return nil
	}
	parsed, err := strconv.Atoi(matches[1])
	if err != nil || parsed <= 0 {
		return nil
	}
	return &parsed
}

func fanzaSplitList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := regexp.MustCompile(`\s+|、|,|/`).Split(raw, -1)
	items := make([]string, 0, len(parts))
	seen := map[string]struct{}{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if _, ok := seen[part]; ok {
			continue
		}
		seen[part] = struct{}{}
		items = append(items, part)
	}
	return items
}

func nonNilStringSlice(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

func fanzaParseNumber(s string) string {
	if matches := regexp.MustCompile(`(?i)([A-Z]+)0*([0-9]+)`).FindStringSubmatch(s); len(matches) == 3 {
		n, _ := strconv.Atoi(matches[2])
		return strings.ToUpper(matches[1]) + "-" + fmt.Sprintf("%03d", n)
	}
	return strings.ToUpper(strings.TrimSpace(s))
}
