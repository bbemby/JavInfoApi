package main

import (
	"context"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strings"
)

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
	includeTotal, ok := parseIncludeTotal(p.c)
	if !ok {
		return gin.H{"error": "include_total must be a boolean"}, http.StatusBadRequest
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

	totalCount := -1
	if shouldCountEntityTotal(includeTotal) {
		err := pool.QueryRow(p.ctx, p.countQuery+" "+whereClause, args...).Scan(&totalCount)
		if err != nil {
			return gin.H{"error": err.Error()}, http.StatusInternalServerError
		}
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

func shouldCountEntityTotal(includeTotal bool) bool {
	return includeTotal
}
