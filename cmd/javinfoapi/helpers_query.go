package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

const deepPaginationOffsetWarningThreshold = 5000

func getQueryInt(c *gin.Context, key string, defaultVal int) int {
	if val := c.Query(key); val != "" {
		if i, err := parsePositiveInt(val); err == nil {
			return i
		}
	}
	return defaultVal
}

func writeBadRequest(c *gin.Context, msg string) {
	c.JSON(http.StatusBadRequest, gin.H{"error": msg})
}

func parsePositiveQueryInt(c *gin.Context, key string, defaultVal int) (int, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return defaultVal, true
	}
	parsed, err := parsePositiveInt(raw)
	if err != nil {
		writeBadRequest(c, key+" must be a positive integer")
		return 0, false
	}
	return parsed, true
}

func parsePaginationParams(c *gin.Context, defaultPageSize, maxPageSize int) (int, int, bool) {
	page, ok := parsePositiveQueryInt(c, "page", 1)
	if !ok {
		return 0, 0, false
	}
	pageSize, ok := parsePositiveQueryInt(c, "page_size", defaultPageSize)
	if !ok {
		return 0, 0, false
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}
	return page, pageSize, true
}

func parsePositiveQueryFilter(c *gin.Context, key string) (int, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return 0, true
	}
	parsed, err := parsePositiveInt(raw)
	if err != nil {
		writeBadRequest(c, key+" must be a positive integer")
		return 0, false
	}
	return parsed, true
}

func parseIncludeTotal(c *gin.Context) (bool, bool) {
	raw := strings.TrimSpace(c.Query("include_total"))
	if raw == "" {
		return true, true
	}
	switch strings.ToLower(raw) {
	case "1", "true", "t", "yes", "y", "on":
		return true, true
	case "0", "false", "f", "no", "n", "off":
		return false, true
	default:
		writeBadRequest(c, "include_total must be a boolean")
		return false, false
	}
}

func parseBoolQuery(c *gin.Context, key string, defaultVal bool) (bool, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return defaultVal, true
	}
	switch strings.ToLower(raw) {
	case "1", "true", "t", "yes", "y", "on":
		return true, true
	case "0", "false", "f", "no", "n", "off":
		return false, true
	default:
		writeBadRequest(c, key+" must be a boolean")
		return false, false
	}
}

func parseOptionalBoolQuery(c *gin.Context, key string) *bool {
	raw := c.Query(key)
	if raw == "" {
		return nil
	}
	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		return nil
	}
	return &parsed
}

func parseRandomQuery(c *gin.Context) (bool, bool) {
	raw := strings.TrimSpace(c.Query("random"))
	if raw == "" {
		return false, true
	}
	switch strings.ToLower(raw) {
	case "1", "true", "t", "yes", "y", "on":
		return true, true
	case "0", "false", "f", "no", "n", "off":
		return false, true
	default:
		writeBadRequest(c, "random must be a boolean")
		return false, false
	}
}

func parsePositiveInt(s string) (int, error) {
	var n int
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return 0, fmt.Errorf("not a positive integer")
		}
		n = n*10 + int(ch-'0')
	}
	if n == 0 {
		return 0, fmt.Errorf("not a positive integer")
	}
	return n, nil
}

func warnDeepPagination(c *gin.Context, page, pageSize int, cursorUsed bool) {
	if c == nil || cursorUsed || page <= 1 || pageSize <= 0 {
		return
	}
	if (page-1)*pageSize >= deepPaginationOffsetWarningThreshold {
		addQueryWarning(c, "deep_pagination_use_cursor")
	}
}

func warnSearchQueryBudget(c *gin.Context, q string) {
	if c == nil || strings.TrimSpace(q) == "" {
		return
	}
	if len([]rune(strings.TrimSpace(q))) < 2 {
		addQueryWarning(c, "short_text_search")
	}
}

// listEntityParams holds common parameters for paginated list endpoints.
