package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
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

func normalizeDVDIDForLookup(id string) string {
	id = strings.TrimSpace(id)
	id = strings.ReplaceAll(id, "-", "")
	id = strings.ReplaceAll(id, "_", "")
	id = strings.ReplaceAll(id, " ", "")
	return strings.ToLower(id)
}

func contentIDFallbackFromDVDID(id string) string {
	normalized := normalizeDVDIDForLookup(id)
	matches := dvdLookupContentIDRegex.FindStringSubmatch(normalized)
	if len(matches) == 3 {
		return matches[1] + matches[2]
	}
	return ""
}

var dvdLookupContentIDRegex = regexp.MustCompile(`^([a-z]+)([0-9]+)$`)

// resolveIDs looks up entity IDs by name using ILIKE on the given columns.
// Returns the matched IDs. Caller should use buildInClause to construct SQL.
func resolveIDs(ctx context.Context, table string, name string, columns ...string) ([]int, error) {
	if name == "" {
		return nil, nil
	}
	var conditions []string
	for _, col := range columns {
		conditions = append(conditions, col+" ILIKE $1")
	}
	query := fmt.Sprintf("SELECT id FROM %s WHERE %s LIMIT 1000", table, strings.Join(conditions, " OR "))

	rows, err := pool.Query(ctx, query, "%"+name+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// buildInClause builds an IN (...) clause fragment and appends args.
// Returns the clause fragment (e.g. " AND maker_id IN ($2,$3)") and the updated argIndex.
func buildInClause(prefix string, ids []int, args *[]interface{}, argIndex *int) string {
	if len(ids) == 0 {
		return ""
	}
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		*args = append(*args, id)
		placeholders[i] = fmt.Sprintf("$%d", *argIndex)
		*argIndex++
	}
	return fmt.Sprintf(" %s IN (%s)", prefix, strings.Join(placeholders, ","))
}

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
type listEntityParams struct {
	ctx         context.Context
	c           *gin.Context
	table       string
	searchCols  []string // columns to ILIKE search on
	countQuery  string   // base count query, e.g. "SELECT COUNT(*) FROM derived_maker"
	selectQuery string   // base select without WHERE/LIMIT, e.g. "SELECT id, name_en, name_ja FROM derived_maker"
	defaultSort string   // e.g. "ORDER BY name_en"
	scanFn      func(pgx.Rows) (interface{}, error)
}

// listEntity is a generic paginated list handler for simple entities (makers, labels, series, categories).
func listEntity(p listEntityParams) {
	data, status := listEntityData(p)
	p.c.JSON(status, data)
}

func listEntityData(p listEntityParams) (interface{}, int) {
	q := p.c.Query("q")
	page, pageSize, ok := parsePaginationParams(p.c, 20, 100)
	if !ok {
		return gin.H{"error": "invalid pagination parameters"}, http.StatusBadRequest
	}
	offset := (page - 1) * pageSize

	whereClause := "WHERE 1=1"
	args := []interface{}{}
	argIndex := 1

	if q != "" && len(p.searchCols) > 0 {
		var conditions []string
		for range p.searchCols {
			conditions = append(conditions, fmt.Sprintf("%s ILIKE $%d", "%s", argIndex))
			argIndex++
		}
		// Rebuild with actual column names
		conditions = make([]string, len(p.searchCols))
		for i, col := range p.searchCols {
			conditions[i] = fmt.Sprintf("%s ILIKE $%d", col, i+1)
		}
		whereClause += " AND (" + strings.Join(conditions, " OR ") + ")"
		searchPattern := "%" + q + "%"
		for range p.searchCols {
			args = append(args, searchPattern)
		}
		argIndex = len(p.searchCols) + 1
	}

	var totalCount int
	err := pool.QueryRow(p.ctx, p.countQuery+" "+whereClause, args...).Scan(&totalCount)
	if err != nil {
		return gin.H{"error": err.Error()}, http.StatusInternalServerError
	}

	args = append(args, pageSize, offset)
	rows, err := pool.Query(p.ctx, fmt.Sprintf("%s %s %s LIMIT $%d OFFSET $%d",
		p.selectQuery, whereClause, p.defaultSort, argIndex, argIndex+1), args...)
	if err != nil {
		return gin.H{"error": err.Error()}, http.StatusInternalServerError
	}
	defer rows.Close()

	results := []interface{}{}
	for rows.Next() {
		item, err := p.scanFn(rows)
		if err == nil {
			results = append(results, item)
		}
	}

	return PaginatedResponse{
		Data:       results,
		Page:       page,
		PageSize:   pageSize,
		TotalCount: totalCount,
		TotalPages: calculateTotalPages(totalCount, pageSize),
	}, http.StatusOK
}
