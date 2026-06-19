package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
)

// JavBus as a 鸡源 (FilmographyProvider).
//
// Flow: actress name -> /ja/searchstar/{name} -> the matching <a class="avatar-box">
// gives the star id -> /ja/star/{id} (paginated /{id}/{n}) renders the same
// .movie-box grid the search results use, so the works are parsed with the same
// field helpers as convertSearchResults.
//
// Identity safety: a star is accepted only when its avatar title matches the
// requested name exactly. Ambiguous or non-matching results yield no star id and
// therefore no filmography — we never guess which actress a page belongs to.

const javbusFilmographyMaxPages = 60

var (
	javbusAvatarBoxRegex = regexp.MustCompile(`(?is)<a[^>]+class=["'][^"']*\bavatar-box\b[^"']*["'][^>]+href=["'][^"']*/star/([0-9a-z]+)["'][^>]*>(.*?)</a>`)
	javbusImgTitleRegex  = regexp.MustCompile(`(?is)<img[^>]+title=["']([^"']*)["']`)
	javbusMovieBoxRegex  = regexp.MustCompile(`(?is)<a[^>]+class=["'][^"']*\bmovie-box\b[^"']*["'][^>]+href=["']([^"']+)["'][^>]*>(.*?)</a>`)
)

func (c *JavBusClient) GetAllTalentFilmography(ctx context.Context, name string) ([]FilmographyItem, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("actress name is required")
	}

	searchURL := c.baseURL + "ja/searchstar/" + url.PathEscape(name)
	searchBody, err := c.get(ctx, searchURL)
	if err != nil {
		return nil, err
	}
	starID := parseJavBusStarID(searchBody, name)
	if starID == "" {
		// No unambiguous star page for this name. Return nothing rather than
		// scraping an unrelated actress.
		return nil, nil
	}

	seen := map[string]struct{}{}
	items := []FilmographyItem{}
	for page := 1; page <= javbusFilmographyMaxPages; page++ {
		pageURL := c.baseURL + "ja/star/" + url.PathEscape(starID)
		if page > 1 {
			pageURL = fmt.Sprintf("%sja/star/%s/%d", c.baseURL, url.PathEscape(starID), page)
		}
		body, err := c.get(ctx, pageURL)
		if err != nil {
			break // ran past the last page (404/redirect) — stop cleanly
		}
		added := 0
		for _, item := range c.parseStarFilmographyPage(pageURL, body) {
			if _, ok := seen[item.SourceMovieID]; ok {
				continue
			}
			seen[item.SourceMovieID] = struct{}{}
			items = append(items, item)
			added++
		}
		if added == 0 {
			break // no new works on this page — reached the end
		}
	}
	return items, nil
}

// parseJavBusStarID returns the star id whose avatar title exactly matches name.
// Multiple distinct ids or no exact-name match yield "" (ambiguous / not found).
func parseJavBusStarID(body []byte, name string) string {
	target := strings.TrimSpace(name)
	id := ""
	for _, match := range javbusAvatarBoxRegex.FindAllStringSubmatch(string(body), -1) {
		if len(match) != 3 {
			continue
		}
		candidateID := strings.ToLower(strings.TrimSpace(match[1]))
		if candidateID == "" {
			continue
		}
		titleMatch := javbusImgTitleRegex.FindStringSubmatch(match[2])
		if len(titleMatch) != 2 {
			continue
		}
		if strings.TrimSpace(html.UnescapeString(titleMatch[1])) != target {
			continue
		}
		if id != "" && id != candidateID {
			return "" // two different stars match the same name — ambiguous
		}
		id = candidateID
	}
	return id
}

// parseStarFilmographyPage parses one page of a star's works grid. The star page
// reuses the same .movie-box markup as search results, so it shares the field
// helpers (javbusSearchNumber / javbusSearchDate / javbusSearchTitle).
func (c *JavBusClient) parseStarFilmographyPage(pageURL string, raw []byte) []FilmographyItem {
	items := []FilmographyItem{}
	for _, match := range javbusMovieBoxRegex.FindAllStringSubmatch(string(raw), -1) {
		if len(match) != 3 {
			continue
		}
		sourceURL := c.absoluteURL(html.UnescapeString(strings.TrimSpace(match[1])))
		sourceMovieID := c.normalizeMovieID(sourceURL)
		if sourceMovieID == "" {
			continue
		}
		block := match[2]
		rawNumber := firstNonEmpty(javbusSearchNumber(block), sourceMovieID)
		profile := BuildMovieNumberProfile(rawNumber, javbusSourceName)
		rawData, _ := json.Marshal(map[string]any{"page_url": pageURL, "source_url": sourceURL})
		items = append(items, FilmographyItem{
			Source:           javbusSourceName,
			SourceMovieID:    sourceMovieID,
			SourceURL:        sourceURL,
			RawNumber:        rawNumber,
			NormalizedNumber: firstNonEmpty(profile.CanonicalNumber, normalizeMovieNumber(rawNumber)),
			Title:            javbusSearchTitle(block),
			ReleaseDate:      fanzaParseDate(javbusSearchDate(block, 2)),
			RawData:          rawData,
		})
	}
	return items
}
