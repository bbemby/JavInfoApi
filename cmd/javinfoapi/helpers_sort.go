package main

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"strings"
)

var validSortFields = map[string]bool{
	"release_date": true,
	"content_id":   true,
	"dvd_id":       true,
	"title_en":     true,
	"title_ja":     true,
	"runtime_mins": true,
}

var nullsLastFields = map[string]bool{
	"release_date": true,
	"runtime_mins": true,
}

type sortPart struct {
	field string
	dir   string
}

func parseSortParts(sortBy string) ([]sortPart, error) {
	if strings.TrimSpace(sortBy) == "" {
		return nil, nil
	}

	var parts []sortPart
	for _, part := range strings.Split(sortBy, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		field := part
		dir := "ASC"
		if idx := strings.LastIndex(part, ":"); idx > 0 {
			field = strings.TrimSpace(part[:idx])
			rawDir := strings.ToLower(strings.TrimSpace(part[idx+1:]))
			switch rawDir {
			case "asc":
				dir = "ASC"
			case "desc":
				dir = "DESC"
			default:
				return nil, fmt.Errorf("sort_by direction must be asc or desc")
			}
		}
		if !validSortFields[field] {
			return nil, fmt.Errorf("unsupported sort_by field: %s", field)
		}
		parts = append(parts, sortPart{field: field, dir: dir})
	}
	return parts, nil
}

// parseSortClause parses a sort_by parameter like "field1:asc,field2:desc" into an ORDER BY clause.
// tablePrefix is prepended to field names (e.g. "v." for joined queries).

// parseSortClause parses a sort_by parameter like "field1:asc,field2:desc" into an ORDER BY clause.
// tablePrefix is prepended to field names (e.g. "v." for joined queries).
func parseSortClause(sortBy string, tablePrefix string) string {
	if sortBy == "" {
		return "ORDER BY " + tablePrefix + "release_date DESC NULLS LAST, " + tablePrefix + "content_id DESC"
	}

	parts, err := parseSortParts(sortBy)
	if err != nil || len(parts) == 0 {
		return "ORDER BY " + tablePrefix + "release_date DESC NULLS LAST, " + tablePrefix + "content_id DESC"
	}

	var clauses []string
	for _, part := range parts {
		field := part.field
		dir := part.dir
		clause := tablePrefix + field + " " + dir
		if nullsLastFields[field] {
			clause += " NULLS LAST"
		}
		clauses = append(clauses, clause)
	}

	if len(clauses) == 0 {
		return "ORDER BY " + tablePrefix + "release_date DESC NULLS LAST, " + tablePrefix + "content_id DESC"
	}
	return "ORDER BY " + strings.Join(clauses, ", ")
}

func parseSortClauseStrict(c *gin.Context, sortBy string, tablePrefix string) (string, bool) {
	if strings.TrimSpace(sortBy) == "" {
		return parseSortClause("", tablePrefix), true
	}
	if _, err := parseSortParts(sortBy); err != nil {
		writeBadRequest(c, err.Error())
		return "", false
	}
	return parseSortClause(sortBy, tablePrefix), true
}
