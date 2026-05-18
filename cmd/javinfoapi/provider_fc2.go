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

type FC2Client struct {
	baseURL    string
	httpClient *http.Client
}

func NewFC2Client() *FC2Client {
	return NewFC2ClientWithBaseURL("https://adult.contents.fc2.com/")
}

func NewFC2ClientWithBaseURL(baseURL string) *FC2Client {
	return &FC2Client{
		baseURL:    strings.TrimRight(baseURL, "/") + "/",
		httpClient: newSourceHTTPClient(30 * time.Second),
	}
}

func (c *FC2Client) Source() string { return fc2SourceName }

func (c *FC2Client) FetchMovieDetail(ctx context.Context, sourceMovieID string) (MovieDetail, error) {
	sourceMovieID = c.normalizeMovieID(sourceMovieID)
	if sourceMovieID == "" {
		return MovieDetail{}, fmt.Errorf("source_movie_id is required")
	}
	detailURL := c.baseURL + "article/" + url.PathEscape(sourceMovieID) + "/"
	body, finalURL, err := c.get(ctx, detailURL)
	if err != nil {
		return MovieDetail{}, err
	}
	if !fc2PageMatchesMovie(sourceMovieID, body) {
		return MovieDetail{}, fmt.Errorf("fc2 detail page did not match FC2-PPV-%s", sourceMovieID)
	}
	detail := c.convertDetail(sourceMovieID, finalURL, body)
	if detail.Title == "" && detail.CoverURL == "" {
		return MovieDetail{}, fmt.Errorf("fc2 detail page did not contain movie data")
	}
	return detail, nil
}

func (c *FC2Client) SearchMovie(ctx context.Context, keyword string) ([]MovieSearchCandidate, error) {
	digits := fc2Digits(keyword, normalizeMovieAliasValue(keyword))
	if digits == "" {
		return nil, nil
	}
	searchURL := c.baseURL + "search/?keyword=" + url.QueryEscape("FC2-PPV-"+digits)
	body, finalURL, err := c.get(ctx, searchURL)
	if err != nil {
		return nil, err
	}
	return c.convertSearchResults(finalURL, digits, body), nil
}

func (c *FC2Client) normalizeMovieID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if parsed, err := url.Parse(id); err == nil && parsed.Host != "" {
		id = path.Base(strings.TrimRight(parsed.Path, "/"))
	}
	if digits := fc2Digits(id, normalizeMovieAliasValue(id)); digits != "" {
		return digits
	}
	if regexp.MustCompile(`^[0-9]+$`).MatchString(id) {
		return trimNumberPadding(id)
	}
	return ""
}

func (c *FC2Client) get(ctx context.Context, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X) AppleWebKit/537.36 Chrome/124 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "ja,en-US;q=0.8,en;q=0.6")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.Request.URL.String(), fmt.Errorf("fc2 request failed: %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, avbaseMaxResponseBytes+1))
	return raw, resp.Request.URL.String(), err
}

func (c *FC2Client) convertDetail(sourceMovieID, detailURL string, raw []byte) MovieDetail {
	text := string(raw)
	fields := fc2DetailFields(text)
	rawNumber := "FC2-PPV-" + sourceMovieID
	coverURL := c.absoluteURL(firstNonEmpty(
		fanzaMetaContent(text, "og:image"),
		fc2MetaContent(text, "twitter:image"),
		fc2ElementAttr(text, "a", "href", `(?i)sample|large|image`),
		fc2FirstContentImage(text),
	))
	coverThumbURL := c.absoluteURL(firstNonEmpty(
		fc2MetaContent(text, "twitter:image"),
		fc2FirstContentImage(text),
		coverURL,
	))
	title := firstNonEmpty(fc2Title(text), fields["タイトル"])
	if looksLikeDefaultTitle(title) {
		title = ""
	}
	if looksLikeDefaultImage(coverURL) {
		coverURL = ""
	}
	if looksLikeDefaultImage(coverThumbURL) {
		coverThumbURL = coverURL
	}
	samples := c.absoluteURLs(fc2SampleImages(text))
	rawData, _ := json.Marshal(map[string]any{
		"source_url": detailURL,
		"fields":     fields,
	})
	return MovieDetail{
		Source:           fc2SourceName,
		SourceMovieID:    sourceMovieID,
		SourceURL:        detailURL,
		RawNumber:        rawNumber,
		NormalizedNumber: normalizeMovieNumber(rawNumber),
		DisplayNumber:    displayDVDID(rawNumber),
		Title:            title,
		ReleaseDate:      fanzaParseDate(firstNonEmpty(fields["販売日"], fields["配信開始日"], fields["公開日"])),
		RuntimeMins:      fanzaParseRuntime(firstNonEmpty(fields["収録時間"], fields["再生時間"], fc2RuntimeText(text))),
		MakerName:        firstNonEmpty(fields["販売者"], fields["メーカー"], fc2SellerName(text)),
		LabelName:        fields["サークル"],
		SeriesName:       fields["シリーズ"],
		CategoryNames:    nonNilStringSlice(firstNonEmptyStringSlice(fc2ListField(firstNonEmpty(fields["タグ"], fields["ジャンル"], fields["カテゴリ"])), fc2ArticleTags(text))),
		ActorNames:       nonNilStringSlice(fc2ListField(firstNonEmpty(fields["出演者"], fields["女優"]))),
		Summary:          firstNonEmpty(fanzaMetaContent(text, "og:description"), fc2MetaContent(text, "description")),
		CoverURL:         coverURL,
		CoverThumbURL:    coverThumbURL,
		SampleImageURLs:  samples,
		SampleMovieURL:   fc2SampleMovie(text),
		RawData:          rawData,
		FetchedAt:        time.Now().UTC(),
	}
}

func (c *FC2Client) convertSearchResults(searchURL, digits string, raw []byte) []MovieSearchCandidate {
	text := string(raw)
	linkRegex := regexp.MustCompile(`(?is)<a[^>]+href=["']([^"']*/article/([0-9]+)/?[^"']*)["'][^>]*>(.*?)</a>`)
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
		rawNumber := "FC2-PPV-" + sourceMovieID
		sourceURL := c.absoluteURL(html.UnescapeString(match[1]))
		block := match[3]
		rawData, _ := json.Marshal(map[string]any{
			"search_url": searchURL,
			"source_url": sourceURL,
		})
		candidates = append(candidates, MovieSearchCandidate{
			Source:           fc2SourceName,
			SourceMovieID:    sourceMovieID,
			SourceURL:        sourceURL,
			RawNumber:        rawNumber,
			NormalizedNumber: normalizeMovieNumber(rawNumber),
			DisplayNumber:    displayDVDID(rawNumber),
			Title:            fc2CleanHTML(block),
			CoverURL:         c.absoluteURL(fc2FirstImage(block)),
			Confidence:       fc2SearchConfidence(digits, sourceMovieID),
			RawData:          rawData,
		})
	}
	return candidates
}

func (c *FC2Client) absoluteURL(raw string) string {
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

func (c *FC2Client) absoluteURLs(rawItems []string) []string {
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

func firstNonEmptyStringSlice(items ...[]string) []string {
	for _, item := range items {
		if len(item) > 0 {
			return item
		}
	}
	return nil
}

func fc2DetailFields(text string) map[string]string {
	fields := map[string]string{}
	for _, pattern := range []string{
		`(?is)<tr[^>]*>\s*<th[^>]*>(.*?)</th>\s*<td[^>]*>(.*?)</td>`,
		`(?is)<dt[^>]*>(.*?)</dt>\s*<dd[^>]*>(.*?)</dd>`,
		`(?is)<li[^>]*>\s*<span[^>]*class=["'][^"']*(?:label|ttl|title)[^"']*["'][^>]*>(.*?)</span>\s*<span[^>]*>(.*?)</span>`,
	} {
		for _, match := range regexp.MustCompile(pattern).FindAllStringSubmatch(text, -1) {
			if len(match) != 3 {
				continue
			}
			key := strings.TrimSuffix(fc2CleanHTML(match[1]), "：")
			value := fc2CleanHTML(match[2])
			if key != "" && value != "" {
				fields[key] = value
			}
		}
	}
	return fields
}

func fc2PageMatchesMovie(sourceMovieID string, raw []byte) bool {
	sourceMovieID = trimNumberPadding(sourceMovieID)
	if sourceMovieID == "" {
		return false
	}
	text := strings.ToLower(string(raw))
	if strings.Contains(text, "fc2-ppv-"+sourceMovieID) || strings.Contains(text, "fc2 ppv "+sourceMovieID) {
		return true
	}
	if strings.Contains(text, "/article/"+sourceMovieID+"/") || strings.Contains(text, "/article/"+sourceMovieID+"?") {
		return true
	}
	return false
}

func fc2Title(text string) string {
	for _, pattern := range []string{
		`(?is)<meta[^>]+property=["']og:title["'][^>]+content=["']([^"']+)["']`,
		`(?is)<meta[^>]+name=["']twitter:title["'][^>]+content=["']([^"']+)["']`,
		`(?is)<meta[^>]+content=["']([^"']+)["'][^>]+property=["']og:title["']`,
		`(?is)<meta[^>]+content=["']([^"']+)["'][^>]+name=["']twitter:title["']`,
		`(?is)<h1[^>]*>(.*?)</h1>`,
		`(?is)<h2[^>]*>(.*?)</h2>`,
		`(?is)<div[^>]+class=["'][^"']*items_article_headerInfo[^"']*["'][^>]*>.*?<h3[^>]*>(.*?)</h3>`,
		`(?is)<title[^>]*>(.*?)</title>`,
	} {
		matches := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if len(matches) == 2 {
			title := fc2CleanHTML(matches[1])
			title = regexp.MustCompile(`(?i)^FC2[-\s]*PPV[-\s]*[0-9]+\s*`).ReplaceAllString(title, "")
			title = regexp.MustCompile(`(?i)\s*FC2[-\s]*PPV[-\s]*[0-9]+\s*$`).ReplaceAllString(title, "")
			title = regexp.MustCompile(`(?i)\s*[-|]\s*FC2.*$`).ReplaceAllString(title, "")
			return strings.TrimSpace(title)
		}
	}
	return ""
}

func fc2FirstImage(text string) string {
	matches := regexp.MustCompile(`(?is)<img[^>]+src=["']([^"']+)["']`).FindStringSubmatch(text)
	if len(matches) == 2 {
		return html.UnescapeString(strings.TrimSpace(matches[1]))
	}
	return ""
}

func fc2FirstContentImage(text string) string {
	for _, match := range regexp.MustCompile(`(?is)<img[^>]+src=["']([^"']+)["']`).FindAllStringSubmatch(text, -1) {
		if len(match) != 2 {
			continue
		}
		raw := html.UnescapeString(strings.TrimSpace(match[1]))
		if raw == "" || looksLikeDefaultImage(raw) {
			continue
		}
		lower := strings.ToLower(raw)
		if strings.Contains(lower, "contents-thumbnail") || strings.Contains(lower, "storage") || strings.Contains(lower, "/article/") {
			return raw
		}
	}
	return ""
}

func fc2MetaContent(text, name string) string {
	for _, pattern := range []string{
		fmt.Sprintf(`(?is)<meta[^>]+name=["']%s["'][^>]+content=["']([^"']+)["']`, regexp.QuoteMeta(name)),
		fmt.Sprintf(`(?is)<meta[^>]+content=["']([^"']+)["'][^>]+name=["']%s["']`, regexp.QuoteMeta(name)),
	} {
		matches := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if len(matches) == 2 {
			return html.UnescapeString(strings.TrimSpace(matches[1]))
		}
	}
	return ""
}

func fc2RuntimeText(text string) string {
	matches := regexp.MustCompile(`(?is)<p[^>]+class=["'][^"']*items_article_info[^"']*["'][^>]*>(.*?)</p>`).FindStringSubmatch(text)
	if len(matches) == 2 {
		return fc2CleanHTML(matches[1])
	}
	return ""
}

func fc2SellerName(text string) string {
	matches := regexp.MustCompile(`(?is)\bby\s*<a[^>]+href=["'][^"']*/users/[^"']+["'][^>]*>(.*?)</a>`).FindStringSubmatch(text)
	if len(matches) == 2 {
		return fc2CleanHTML(matches[1])
	}
	return ""
}

func fc2ArticleTags(text string) []string {
	items := []string{}
	seen := map[string]struct{}{}
	for _, match := range regexp.MustCompile(`(?is)<a[^>]+class=["'][^"']*\btagTag\b[^"']*["'][^>]*>(.*?)</a>`).FindAllStringSubmatch(text, -1) {
		if len(match) != 2 {
			continue
		}
		item := fc2CleanHTML(match[1])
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

func fc2SampleImages(text string) []string {
	items := []string{}
	seen := map[string]struct{}{}
	for _, match := range regexp.MustCompile(`(?is)<(?:a|img)[^>]+(?:href|src)=["']([^"']+\.(?:jpg|jpeg|png)(?:\?[^"']*)?)["']`).FindAllStringSubmatch(text, -1) {
		if len(match) != 2 {
			continue
		}
		raw := html.UnescapeString(strings.TrimSpace(match[1]))
		lower := strings.ToLower(raw)
		if !(strings.Contains(lower, "sample") || strings.Contains(lower, "article") || strings.Contains(lower, "contents.fc2.com")) {
			continue
		}
		if _, ok := seen[raw]; ok {
			continue
		}
		seen[raw] = struct{}{}
		items = append(items, raw)
	}
	return items
}

func fc2SampleMovie(text string) string {
	for _, match := range regexp.MustCompile(`(?is)["'](https?://[^"']+\.(?:mp4|m3u8)(?:\?[^"']*)?)["']`).FindAllStringSubmatch(text, -1) {
		if len(match) != 2 {
			continue
		}
		raw := html.UnescapeString(strings.TrimSpace(match[1]))
		if strings.Contains(strings.ToLower(raw), "sample") {
			return raw
		}
	}
	return ""
}

func fc2ElementAttr(text, tag, attr, containsPattern string) string {
	pattern := fmt.Sprintf(`(?is)<%s[^>]+%s=["']([^"']+)["'][^>]*>`, regexp.QuoteMeta(tag), regexp.QuoteMeta(attr))
	contains := regexp.MustCompile(containsPattern)
	for _, match := range regexp.MustCompile(pattern).FindAllStringSubmatch(text, -1) {
		if len(match) != 2 {
			continue
		}
		raw := html.UnescapeString(strings.TrimSpace(match[1]))
		if contains.MatchString(raw) {
			return raw
		}
	}
	return ""
}

func fc2ListField(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	raw = strings.ReplaceAll(raw, "、", " ")
	raw = strings.ReplaceAll(raw, ",", " ")
	return strings.Fields(raw)
}

func fc2CleanHTML(value string) string {
	return fanzaCleanHTML(value)
}

func fc2SearchConfidence(expectedDigits, actualDigits string) float64 {
	if trimNumberPadding(expectedDigits) == trimNumberPadding(actualDigits) {
		return 0.98
	}
	return 0.60
}
