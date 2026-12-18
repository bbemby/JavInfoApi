package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// Magnet is one torrent / magnet link for a video.
type Magnet struct {
	Name     string `json:"name"`
	Hash     string `json:"hash"`
	Magnet   string `json:"magnet"`
	Size     int64  `json:"size,omitempty"`      // bytes
	SizeText string `json:"size_text,omitempty"` // human readable, e.g. "2.0 GiB"
	Seeders  int    `json:"seeders,omitempty"`
	Leechers int    `json:"leechers,omitempty"`
	Date     string `json:"date,omitempty"`
	Cnsub    bool   `json:"cnsub"`
	HD       bool   `json:"hd"`
	Source   string `json:"source"`
}

const magnetMaxResults = 50

// ---- runtime settings -------------------------------------------------------

type magnetRuntimeConfig struct {
	mu             sync.RWMutex
	enabled        bool
	sukebeiBaseURL string
	javdbCliBin    string
	javbusEnabled  bool
	javbusBaseURL  string
	javbusCookie   string
	javbusQuizFile string
	javbusDVCookie string
	cacheTTL       time.Duration
}

var magnetRuntime = &magnetRuntimeConfig{
	enabled:        true,
	sukebeiBaseURL: "https://sukebei.nyaa.si",
	javbusEnabled:  true,
	javbusBaseURL:  "https://www.javbus.com",
	cacheTTL:       10 * time.Minute,
}

func configureMagnetRuntime(cfg Config) {
	magnetRuntime.mu.Lock()
	defer magnetRuntime.mu.Unlock()
	magnetRuntime.enabled = cfg.MagnetsEnabled
	if strings.TrimSpace(cfg.SukebeiBaseURL) != "" {
		magnetRuntime.sukebeiBaseURL = strings.TrimRight(strings.TrimSpace(cfg.SukebeiBaseURL), "/")
	}
	magnetRuntime.javdbCliBin = strings.TrimSpace(cfg.JavdbCliBin)
	magnetRuntime.javbusEnabled = cfg.JavbusMagnetsEnabled
	if strings.TrimSpace(cfg.JavbusBaseURL) != "" {
		magnetRuntime.javbusBaseURL = strings.TrimRight(strings.TrimSpace(cfg.JavbusBaseURL), "/")
	}
	magnetRuntime.javbusCookie = strings.TrimSpace(cfg.JavbusCookieFile)
	magnetRuntime.javbusQuizFile = strings.TrimSpace(cfg.JavbusQuizFile)
	magnetRuntime.javbusDVCookie = strings.TrimSpace(cfg.JavbusDVCookie)
	if cfg.MagnetCacheTTLSeconds > 0 {
		magnetRuntime.cacheTTL = time.Duration(cfg.MagnetCacheTTLSeconds) * time.Second
	}
}

func magnetEnabled() bool {
	magnetRuntime.mu.RLock()
	defer magnetRuntime.mu.RUnlock()
	return magnetRuntime.enabled
}

func magnetSettingsSnapshot() (baseURL, javdbBin string, ttl time.Duration) {
	magnetRuntime.mu.RLock()
	defer magnetRuntime.mu.RUnlock()
	return magnetRuntime.sukebeiBaseURL, magnetRuntime.javdbCliBin, magnetRuntime.cacheTTL
}

func javbusSettingsSnapshot() (enabled bool, baseURL, cookieFile, quizFile, dvCookie string) {
	magnetRuntime.mu.RLock()
	defer magnetRuntime.mu.RUnlock()
	return magnetRuntime.javbusEnabled, magnetRuntime.javbusBaseURL,
		magnetRuntime.javbusCookie, magnetRuntime.javbusQuizFile, magnetRuntime.javbusDVCookie
}

// ---- in-memory cache --------------------------------------------------------

type magnetCacheEntry struct {
	expires time.Time
	magnets []Magnet
}

var magnetCache = struct {
	sync.Mutex
	entries map[string]magnetCacheEntry
}{entries: map[string]magnetCacheEntry{}}

func magnetCacheGet(key string) ([]Magnet, bool) {
	magnetCache.Lock()
	defer magnetCache.Unlock()
	entry, ok := magnetCache.entries[key]
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expires) {
		delete(magnetCache.entries, key)
		return nil, false
	}
	out := make([]Magnet, len(entry.magnets))
	copy(out, entry.magnets)
	return out, true
}

func magnetCacheSet(key string, magnets []Magnet, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	magnetCache.Lock()
	defer magnetCache.Unlock()
	if len(magnetCache.entries) > 2048 {
		now := time.Now()
		for k, v := range magnetCache.entries {
			if now.After(v.expires) {
				delete(magnetCache.entries, k)
			}
		}
	}
	copied := make([]Magnet, len(magnets))
	copy(copied, magnets)
	magnetCache.entries[key] = magnetCacheEntry{expires: time.Now().Add(ttl), magnets: copied}
}

// ---- helpers ----------------------------------------------------------------

func normalizeMagnetKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func buildMagnetURI(hash, name string) string {
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return ""
	}
	uri := "magnet:?xt=urn:btih:" + hash
	if name != "" {
		dn := strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
		uri += "&dn=" + dn
	}
	return uri
}

var sizeTextRegex = regexp.MustCompile(`(?i)^\s*([0-9.]+)\s*([KMGT]?)i?B\s*$`)

func parseMagnetSizeBytes(text string) int64 {
	m := sizeTextRegex.FindStringSubmatch(strings.TrimSpace(text))
	if len(m) != 3 {
		return 0
	}
	value, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0
	}
	mult := float64(1)
	switch strings.ToUpper(m[2]) {
	case "K":
		mult = 1024
	case "M":
		mult = 1024 * 1024
	case "G":
		mult = 1024 * 1024 * 1024
	case "T":
		mult = 1024 * 1024 * 1024 * 1024
	}
	return int64(value * mult)
}

var contentIDCodeRegex = regexp.MustCompile(`(?i)^([0-9]*[a-z]+)([0-9]+)$`)

// dvdCodeFromContentID makes a best-effort DVD code from a DMM content id
// (e.g. "ssis00001" -> "SSIS-001", "100tv00031" -> "100TV-031").
func dvdCodeFromContentID(contentID string) string {
	contentID = strings.TrimSpace(contentID)
	if contentID == "" {
		return ""
	}
	if m := contentIDCodeRegex.FindStringSubmatch(contentID); len(m) == 3 {
		num := strings.TrimLeft(m[2], "0")
		if num == "" {
			num = "0"
		}
		for len(num) < 3 {
			num = "0" + num
		}
		return strings.ToUpper(m[1]) + "-" + num
	}
	return displayDVDID(contentID)
}

// ---- sukebei RSS provider ---------------------------------------------------

type sukebeiFeed struct {
	Channel struct {
		Items []sukebeiRSSItem `xml:"item"`
	} `xml:"channel"`
}

type sukebeiRSSItem struct {
	Title    string `xml:"title"`
	Link     string `xml:"link"`
	PubDate  string `xml:"pubDate"`
	InfoHash string `xml:"infoHash"`
	Size     string `xml:"size"`
	Seeders  int    `xml:"seeders"`
	Leechers int    `xml:"leechers"`
}

var cnsubMarkers = []string{"中字", "中文字幕", "中文"}

func parseSukebeiRSS(body []byte, code string) ([]Magnet, error) {
	var feed sukebeiFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, fmt.Errorf("parse sukebei rss: %w", err)
	}
	target := normalizeMagnetKey(code)
	out := make([]Magnet, 0, len(feed.Channel.Items))
	seen := map[string]struct{}{}
	for _, item := range feed.Channel.Items {
		title := html.UnescapeString(strings.TrimSpace(item.Title))
		if target != "" && !strings.Contains(normalizeMagnetKey(title), target) {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(item.InfoHash))
		if hash == "" {
			continue
		}
		if _, ok := seen[hash]; ok {
			continue
		}
		seen[hash] = struct{}{}
		cnsub := false
		for _, marker := range cnsubMarkers {
			if strings.Contains(title, marker) {
				cnsub = true
				break
			}
		}
		upperTitle := strings.ToUpper(title)
		hd := strings.Contains(upperTitle, "HD") || strings.Contains(title, "高清") ||
			strings.Contains(upperTitle, "1080P") || strings.Contains(upperTitle, "2160P")
		sizeText := strings.TrimSpace(item.Size)
		out = append(out, Magnet{
			Name:     title,
			Hash:     hash,
			Magnet:   buildMagnetURI(hash, title),
			Size:     parseMagnetSizeBytes(sizeText),
			SizeText: sizeText,
			Seeders:  item.Seeders,
			Leechers: item.Leechers,
			Date:     strings.TrimSpace(item.PubDate),
			Cnsub:    cnsub,
			HD:       hd,
			Source:   "sukebei",
		})
	}
	sortMagnets(out)
	return out, nil
}

func sortMagnets(items []Magnet) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Cnsub != b.Cnsub {
			return a.Cnsub
		}
		if a.Seeders != b.Seeders {
			return a.Seeders > b.Seeders
		}
		if a.Size != b.Size {
			return a.Size > b.Size
		}
		return a.Hash < b.Hash
	})
}

func searchSukebei(ctx context.Context, baseURL, code string) ([]Magnet, error) {
	u := strings.TrimRight(baseURL, "/") + "/?page=rss&q=" + url.QueryEscape(code)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36")
	req.Header.Set("Accept", "application/rss+xml,application/xml;q=0.9,*/*;q=0.8")
	resp, err := newSourceHTTPClient(20 * time.Second).Do(req)
	if err != nil {
		return nil, fmt.Errorf("sukebei request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("sukebei read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sukebei HTTP %d", resp.StatusCode)
	}
	return parseSukebeiRSS(body, code)
}

// ---- javdb-cli provider (optional) -----------------------------------------

type javdbCliOutput struct {
	MovieID string `json:"movie_id"`
	Magnets []struct {
		Name  string  `json:"name"`
		Hash  string  `json:"hash"`
		Size  float64 `json:"size"` // MB in javdb-cli output
		HD    bool    `json:"hd"`
		Cnsub bool    `json:"cnsub"`
	} `json:"magnets"`
}

func parseJavdbCliMagnets(out []byte) ([]Magnet, error) {
	var data javdbCliOutput
	if err := json.Unmarshal(out, &data); err != nil {
		return nil, fmt.Errorf("parse javdb-cli magnets: %w", err)
	}
	items := make([]Magnet, 0, len(data.Magnets))
	for _, m := range data.Magnets {
		hash := strings.ToLower(strings.TrimSpace(m.Hash))
		if hash == "" {
			continue
		}
		var sizeBytes int64
		if m.Size > 0 {
			sizeBytes = int64(m.Size * 1024 * 1024)
		}
		items = append(items, Magnet{
			Name:     m.Name,
			Hash:     hash,
			Magnet:   buildMagnetURI(hash, m.Name),
			Size:     sizeBytes,
			SizeText: formatMagnetSize(sizeBytes),
			Cnsub:    m.Cnsub,
			HD:       m.HD,
			Source:   "javdb",
		})
	}
	sortMagnets(items)
	return items, nil
}

func formatMagnetSize(size int64) string {
	if size <= 0 {
		return ""
	}
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(size)/float64(div), "KMGTPE"[exp])
}

func searchJavdbCli(ctx context.Context, bin, code string) ([]Magnet, error) {
	if strings.TrimSpace(bin) == "" {
		return nil, nil
	}
	cmd := exec.CommandContext(ctx, bin, "magnets", code, "--json")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("javdb-cli: %w", err)
	}
	return parseJavdbCliMagnets(out)
}

// ---- merge / fetch ----------------------------------------------------------

func mergeMagnets(groups ...[]Magnet) []Magnet {
	byHash := map[string]Magnet{}
	order := make([]string, 0)
	for _, group := range groups {
		for _, m := range group {
			hash := strings.ToLower(strings.TrimSpace(m.Hash))
			if hash == "" {
				continue
			}
			m.Hash = hash
			if m.Magnet == "" {
				m.Magnet = buildMagnetURI(hash, m.Name)
			}
			if existing, ok := byHash[hash]; ok {
				// union flags, keep the first (higher priority) source's fields
				existing.Cnsub = existing.Cnsub || m.Cnsub
				existing.HD = existing.HD || m.HD
				if existing.Seeders == 0 && m.Seeders > 0 {
					existing.Seeders = m.Seeders
				}
				if existing.Size == 0 && m.Size > 0 {
					existing.Size = m.Size
					existing.SizeText = m.SizeText
				}
				byHash[hash] = existing
				continue
			}
			byHash[hash] = m
			order = append(order, hash)
		}
	}
	out := make([]Magnet, 0, len(order))
	for _, hash := range order {
		out = append(out, byHash[hash])
	}
	sortMagnets(out)
	if len(out) > magnetMaxResults {
		out = out[:magnetMaxResults]
	}
	return out
}

// fetchMagnets resolves magnets for a DVD code: optional javdb-cli first, then
// sukebei RSS, merged and cached.
func fetchMagnets(ctx context.Context, code string) ([]Magnet, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("code is required")
	}
	baseURL, javdbBin, ttl := magnetSettingsSnapshot()
	cacheKey := normalizeMagnetKey(code)
	if cached, ok := magnetCacheGet(cacheKey); ok {
		return cached, nil
	}

	var groups [][]Magnet
	var errs []string
	if javdbBin != "" {
		if items, err := searchJavdbCli(ctx, javdbBin, code); err != nil {
			errs = append(errs, err.Error())
		} else if len(items) > 0 {
			groups = append(groups, items)
		}
	}
	if jbEnabled, jbBase, jbCookie, jbQuizFile, jbDVCookie := javbusSettingsSnapshot(); jbEnabled {
		if items, err := searchJavbusMagnets(ctx, jbBase, jbCookie, jbQuizFile, jbDVCookie, code); err != nil {
			errs = append(errs, err.Error())
		} else if len(items) > 0 {
			groups = append(groups, items)
		}
	}
	if items, err := searchSukebei(ctx, baseURL, code); err != nil {
		errs = append(errs, err.Error())
	} else if len(items) > 0 {
		groups = append(groups, items)
	}

	merged := mergeMagnets(groups...)
	if len(merged) == 0 && len(errs) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	magnetCacheSet(cacheKey, merged, ttl)
	return merged, nil
}

// ---- HTTP handlers ----------------------------------------------------------

func getMagnetsByCode(c *gin.Context) {
	if !magnetEnabled() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "magnets are disabled"})
		return
	}
	code := strings.TrimSpace(c.Query("code"))
	if code == "" {
		code = strings.TrimSpace(c.Query("dvd_id"))
	}
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code is required"})
		return
	}
	code = displayDVDID(code)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	items, err := fetchMagnets(ctx, code)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    code,
		"count":   len(items),
		"magnets": items,
	})
}

func getVideoMagnets(c *gin.Context) {
	if !magnetEnabled() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "magnets are disabled"})
		return
	}
	contentID := strings.TrimSpace(c.Param("content_id"))
	if contentID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "content_id is required"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	code := ""
	if pool != nil {
		var dvdID *string
		err := pool.QueryRow(ctx, `SELECT dvd_id FROM derived_video WHERE content_id = $1`, contentID).Scan(&dvdID)
		if err == nil && dvdID != nil && strings.TrimSpace(*dvdID) != "" {
			code = strings.TrimSpace(*dvdID)
		}
	}
	if code == "" {
		code = dvdCodeFromContentID(contentID)
	}
	code = displayDVDID(code)

	items, err := fetchMagnets(ctx, code)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"content_id": contentID,
		"code":       code,
		"count":      len(items),
		"magnets":    items,
	})
}

type magnetBatchRequest struct {
	Codes []string `json:"codes"`
}

func batchGetMagnets(c *gin.Context) {
	if !magnetEnabled() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "magnets are disabled"})
		return
	}
	var req magnetBatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if len(req.Codes) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "codes is required"})
		return
	}
	if len(req.Codes) > 50 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "at most 50 codes per request"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()

	type batchResult struct {
		Code    string   `json:"code"`
		Count   int      `json:"count"`
		Magnets []Magnet `json:"magnets"`
		Error   string   `json:"error,omitempty"`
	}
	results := make([]batchResult, len(req.Codes))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, raw := range req.Codes {
		wg.Add(1)
		go func(i int, raw string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			code := displayDVDID(raw)
			items, err := fetchMagnets(ctx, code)
			r := batchResult{Code: code, Magnets: items, Count: len(items)}
			if err != nil {
				r.Error = err.Error()
			}
			results[i] = r
		}(i, raw)
	}
	wg.Wait()

	c.JSON(http.StatusOK, gin.H{"count": len(results), "results": results})
}

func registerMagnetRoutes(r gin.IRouter) {
	r.GET("/api/v1/magnets", getMagnetsByCode)
	r.POST("/api/v1/magnets/batch", batchGetMagnets)
	r.GET("/api/v1/videos/:content_id/magnets", getVideoMagnets)
	r.GET("/api/v1/magnets/javbus/status", getJavbusStatus)
}
