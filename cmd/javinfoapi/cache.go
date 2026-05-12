package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const cacheStatusHeader = "X-Cache-Status"

type responseCache struct {
	mu      sync.RWMutex
	ttl     time.Duration
	entries map[string]cacheEntry
	metrics cacheMetrics
	now     func() time.Time
}

type cacheEntry struct {
	statusCode  int
	contentType string
	body        []byte
	expiresAt   time.Time
}

type cacheMetrics struct {
	hits   int64
	misses int64
}

var apiResponseCache = newResponseCache(5 * time.Minute)

func newResponseCache(ttl time.Duration) *responseCache {
	return &responseCache{
		ttl:     ttl,
		entries: map[string]cacheEntry{},
		now:     func() time.Time { return time.Now().UTC() },
	}
}

func (c *responseCache) SetTTL(ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ttl = ttl
	if ttl <= 0 {
		c.entries = map[string]cacheEntry{}
	}
}

func (c *responseCache) Enabled() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ttl > 0
}

func (c *responseCache) Get(key string) (cacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		c.metrics.misses++
		return cacheEntry{}, false
	}
	if !entry.expiresAt.After(c.now()) {
		delete(c.entries, key)
		c.metrics.misses++
		return cacheEntry{}, false
	}
	c.metrics.hits++
	return entry, true
}

func (c *responseCache) Set(key string, statusCode int, contentType string, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ttl <= 0 || statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return
	}
	c.entries[key] = cacheEntry{
		statusCode:  statusCode,
		contentType: contentType,
		body:        append([]byte(nil), body...),
		expiresAt:   c.now().Add(c.ttl),
	}
}

func (c *responseCache) Stats() (hits, misses int64, entries int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for key, entry := range c.entries {
		if !entry.expiresAt.After(now) {
			delete(c.entries, key)
		}
	}
	return c.metrics.hits, c.metrics.misses, len(c.entries)
}

func cacheJSON(c *gin.Context, scope string, build func() (interface{}, int)) {
	if shouldBypassCache(c) || !apiResponseCache.Enabled() {
		value, status := build()
		c.Header(cacheStatusHeader, "bypass")
		c.JSON(status, value)
		return
	}

	key := cacheKey(c, scope)
	if entry, ok := apiResponseCache.Get(key); ok {
		c.Header(cacheStatusHeader, "hit")
		c.Data(entry.statusCode, firstNonEmpty(entry.contentType, "application/json; charset=utf-8"), entry.body)
		return
	}

	value, status := build()
	body, err := json.Marshal(value)
	if err != nil {
		c.Header(cacheStatusHeader, "bypass")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to encode response"})
		return
	}
	contentType := "application/json; charset=utf-8"
	if status >= http.StatusOK && status < http.StatusMultipleChoices {
		apiResponseCache.Set(key, status, contentType, body)
	}
	c.Header(cacheStatusHeader, "miss")
	c.Data(status, contentType, body)
}

func shouldBypassCache(c *gin.Context) bool {
	raw := strings.TrimSpace(c.Query("cache"))
	if raw == "" {
		return false
	}
	switch strings.ToLower(raw) {
	case "0", "false", "f", "no", "n", "off":
		return true
	default:
		return false
	}
}

func cacheKey(c *gin.Context, scope string) string {
	values := c.Request.URL.Query()
	sanitized := url.Values{}
	for key, vals := range values {
		if strings.EqualFold(key, "cache") {
			continue
		}
		sanitized[key] = append([]string(nil), vals...)
		sort.Strings(sanitized[key])
	}
	return scope + "?" + sanitized.Encode()
}
