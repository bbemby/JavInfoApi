package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"strings"
)

type videoCursor struct {
	ReleaseDate *string `json:"release_date,omitempty"`
	ContentID   string  `json:"content_id"`
}

func encodeVideoCursor(v Video) string {
	if v.ContentID == "" {
		return ""
	}
	payload := videoCursor{
		ReleaseDate: v.ReleaseDate,
		ContentID:   v.ContentID,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeVideoCursor(raw string) (videoCursor, error) {
	var cursor videoCursor
	if strings.TrimSpace(raw) == "" {
		return cursor, nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return cursor, fmt.Errorf("cursor is invalid")
	}
	if err := json.Unmarshal(decoded, &cursor); err != nil {
		return cursor, fmt.Errorf("cursor is invalid")
	}
	if cursor.ContentID == "" {
		return cursor, fmt.Errorf("cursor is invalid")
	}
	if cursor.ReleaseDate != nil && !isValidDate(*cursor.ReleaseDate) {
		return cursor, fmt.Errorf("cursor is invalid")
	}
	return cursor, nil
}

func appendVideoCursorFilter(whereClause *string, args *[]interface{}, argIndex int, cursor videoCursor) int {
	if cursor.ContentID == "" {
		return argIndex
	}
	if cursor.ReleaseDate != nil {
		*whereClause += fmt.Sprintf(" AND (release_date < $%d::date OR (release_date = $%d::date AND content_id < $%d) OR release_date IS NULL)", argIndex, argIndex, argIndex+1)
		*args = append(*args, *cursor.ReleaseDate, cursor.ContentID)
		return argIndex + 2
	}
	*whereClause += fmt.Sprintf(" AND release_date IS NULL AND content_id < $%d", argIndex)
	*args = append(*args, cursor.ContentID)
	return argIndex + 1
}

func appendYearDateRange(whereClause *string, args *[]interface{}, argIndex int, column string, yearFrom, yearTo int) int {
	if yearFrom > 0 {
		*whereClause += fmt.Sprintf(" AND %s >= $%d::date", column, argIndex)
		*args = append(*args, fmt.Sprintf("%04d-01-01", yearFrom))
		argIndex++
	}
	if yearTo > 0 {
		*whereClause += fmt.Sprintf(" AND %s < $%d::date", column, argIndex)
		*args = append(*args, fmt.Sprintf("%04d-01-01", yearTo+1))
		argIndex++
	}
	return argIndex
}

func parseYearFilters(c *gin.Context) (int, int, int, bool) {
	year, ok := parsePositiveQueryFilter(c, "year")
	if !ok {
		return 0, 0, 0, false
	}
	yearFrom, ok := parsePositiveQueryFilter(c, "year_from")
	if !ok {
		return 0, 0, 0, false
	}
	yearTo, ok := parsePositiveQueryFilter(c, "year_to")
	if !ok {
		return 0, 0, 0, false
	}
	if year > 0 {
		yearFrom = year
		yearTo = year
	}
	if yearFrom > 0 && yearTo > 0 && yearFrom > yearTo {
		writeBadRequest(c, "year_from must be less than or equal to year_to")
		return 0, 0, 0, false
	}
	return year, yearFrom, yearTo, true
}

func parseDateQuery(c *gin.Context, key string) (string, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return "", true
	}
	if !isValidDate(raw) {
		writeBadRequest(c, key+" must be YYYY-MM-DD format")
		return "", false
	}
	return raw, true
}

func calculateTotalPages(totalCount, pageSize int) int {
	if totalCount < 0 {
		return -1
	}
	return (totalCount + pageSize - 1) / pageSize
}
