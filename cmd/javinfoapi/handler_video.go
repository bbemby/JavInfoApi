package main

import (
	"context"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"math/rand"
	"net/http"
	"strings"
	"time"
)

func listVideos(c *gin.Context) {
	page, pageSize, ok := parsePaginationParams(c, 20, 100)
	if !ok {
		return
	}
	includeTotal, ok := parseIncludeTotal(c)
	if !ok {
		return
	}
	rawCursor := c.Query("cursor")
	cursor, err := decodeVideoCursor(rawCursor)
	if err != nil {
		writeBadRequest(c, err.Error())
		return
	}
	offset := (page - 1) * pageSize

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	whereClause := "WHERE 1=1"
	args := []interface{}{}
	argIndex := 1
	if cursor.ContentID != "" {
		argIndex = appendVideoCursorFilter(&whereClause, &args, argIndex, cursor)
	}
	warnDeepPagination(c, page, pageSize, cursor.ContentID != "")

	totalCount := -1
	if includeTotal {
		err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM derived_video").Scan(&totalCount)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	queryLimit := pageSize + 1
	args = append(args, queryLimit, offset)
	rows, err := pool.Query(ctx, fmt.Sprintf(`
		SELECT content_id, dvd_id, title_en, title_ja, runtime_mins, release_date,
			   jacket_thumb_url, site_id, service_code
		FROM derived_video
		%s
		ORDER BY release_date DESC NULLS LAST, content_id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argIndex, argIndex+1), args...)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	videos := []Video{}
	for rows.Next() {
		v, err := scanVideoRow(rows)
		if err != nil {
			continue
		}
		videos = append(videos, v)
	}

	nextCursor := ""
	if len(videos) > pageSize {
		nextCursor = encodeVideoCursor(videos[pageSize-1])
		videos = videos[:pageSize]
	}

	for i := range videos {
		enrichVideoLight(&videos[i])
	}

	c.JSON(http.StatusOK, PaginatedResponse{
		Data:       videos,
		Page:       page,
		PageSize:   pageSize,
		TotalCount: totalCount,
		TotalPages: calculateTotalPages(totalCount, pageSize),
		NextCursor: nextCursor,
	})
}

func getVideo(c *gin.Context) {
	contentID := c.Param("content_id")
	if contentID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "content_id is required"})
		return
	}

	serviceCode := c.Query("service_code")

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	query := `
		SELECT v.content_id, v.dvd_id, v.title_en, v.title_ja, v.comment_en, v.comment_ja,
			   v.runtime_mins, v.release_date, COALESCE(v.sample_url, t.url) as sample_url,
			   v.maker_id, v.label_id, v.series_id,
			   v.jacket_full_url, v.jacket_thumb_url, v.gallery_thumb_first, v.gallery_thumb_last,
			   v.site_id, v.service_code
		FROM derived_video v
		LEFT JOIN source_dmm_trailer t ON v.content_id = t.content_id
		WHERE v.content_id = $1`
	args := []interface{}{contentID}

	if serviceCode != "" {
		query += " AND service_code = $2"
		args = append(args, serviceCode)
	}

	var video Video
	var releaseDate interface{}

	err := pool.QueryRow(ctx, query, args...).Scan(
		&video.ContentID, &video.DvdID, &video.TitleEn, &video.TitleJa,
		&video.CommentEn, &video.CommentJa, &video.RuntimeMins, &releaseDate,
		&video.SampleURL, &video.MakerID, &video.LabelID, &video.SeriesID,
		&video.JacketFullURL, &video.JacketThumbURL, &video.GalleryFirst, &video.GalleryLast,
		&video.SiteID, &video.ServiceCode,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "video not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if releaseDate != nil {
		if td, ok := releaseDate.(time.Time); ok {
			s := td.Format("2006-01-02")
			video.ReleaseDate = &s
		}
	}

	loadRelatedData(ctx, &video)
	loadVideoSupplementFields(ctx, &video)

	enrichVideo(&video)

	// Optional magnets: GET /api/v1/videos/:content_id?magnets=1
	if v := strings.ToLower(strings.TrimSpace(c.Query("magnets"))); v == "1" || v == "true" || v == "yes" {
		if magnetEnabled() {
			code := contentID
			if video.DvdID != nil && strings.TrimSpace(*video.DvdID) != "" {
				code = strings.TrimSpace(*video.DvdID)
			}
			mctx, mcancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
			if ms, err := fetchMagnets(mctx, code); err == nil {
				video.Magnets = ms
			}
			mcancel()
		}
	}

	c.JSON(http.StatusOK, video)
}

func searchVideos(c *gin.Context) {
	query := c.Query("q")
	contentID := c.Query("content_id")
	dvdID := c.Query("dvd_id")
	makerID, ok := parsePositiveQueryFilter(c, "maker_id")
	if !ok {
		return
	}
	makerName := c.Query("maker_name")
	seriesID, ok := parsePositiveQueryFilter(c, "series_id")
	if !ok {
		return
	}
	seriesName := c.Query("series_name")
	actressID, ok := parsePositiveQueryFilter(c, "actress_id")
	if !ok {
		return
	}
	actressName := c.Query("actress_name")
	categoryID, ok := parsePositiveQueryFilter(c, "category_id")
	if !ok {
		return
	}
	categoryName := c.Query("category_name")
	labelID, ok := parsePositiveQueryFilter(c, "label_id")
	if !ok {
		return
	}
	labelName := c.Query("label_name")
	siteID, ok := parsePositiveQueryFilter(c, "site_id")
	if !ok {
		return
	}
	_, yearFrom, yearTo, ok := parseYearFilters(c)
	if !ok {
		return
	}
	runtimeMin, ok := parsePositiveQueryFilter(c, "runtime_min")
	if !ok {
		return
	}
	runtimeMax, ok := parsePositiveQueryFilter(c, "runtime_max")
	if !ok {
		return
	}
	if runtimeMin > 0 && runtimeMax > 0 && runtimeMin > runtimeMax {
		writeBadRequest(c, "runtime_min must be less than or equal to runtime_max")
		return
	}
	releaseDateFrom, ok := parseDateQuery(c, "release_date_from")
	if !ok {
		return
	}
	releaseDateTo, ok := parseDateQuery(c, "release_date_to")
	if !ok {
		return
	}
	if releaseDateFrom != "" && releaseDateTo != "" && releaseDateFrom > releaseDateTo {
		writeBadRequest(c, "release_date_from must be less than or equal to release_date_to")
		return
	}
	serviceCode := c.Query("service_code")
	page, pageSize, ok := parsePaginationParams(c, 20, 100)
	if !ok {
		return
	}
	sortBy := c.Query("sort_by")
	orderClause, ok := parseSortClauseStrict(c, sortBy, "")
	if !ok {
		return
	}
	random, ok := parseRandomQuery(c)
	if !ok {
		return
	}
	if random && strings.TrimSpace(sortBy) != "" {
		writeBadRequest(c, "random cannot be used with sort_by")
		return
	}
	includeTotal, ok := parseIncludeTotal(c)
	if !ok {
		return
	}
	rawCursor := c.Query("cursor")
	cursor, err := decodeVideoCursor(rawCursor)
	if err != nil {
		writeBadRequest(c, err.Error())
		return
	}
	if cursor.ContentID != "" && strings.TrimSpace(sortBy) != "" {
		writeBadRequest(c, "cursor is only supported with the default sort order")
		return
	}
	if cursor.ContentID != "" && random {
		writeBadRequest(c, "cursor cannot be used with random")
		return
	}
	warnDeepPagination(c, page, pageSize, cursor.ContentID != "")
	warnSearchQueryBudget(c, query)
	offset := (page - 1) * pageSize

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	whereClause := "WHERE 1=1"
	args := []interface{}{}
	argIndex := 1
	hasFilter := false

	// Full-text search
	if query != "" {
		whereClause += fmt.Sprintf(" AND (title_en ILIKE $%d OR title_ja ILIKE $%d OR comment_en ILIKE $%d OR comment_ja ILIKE $%d)",
			argIndex, argIndex+1, argIndex+2, argIndex+3)
		searchPattern := "%" + query + "%"
		args = append(args, searchPattern, searchPattern, searchPattern, searchPattern)
		argIndex += 4
		hasFilter = true
	}

	// Exact match filters
	if contentID != "" {
		whereClause += fmt.Sprintf(" AND content_id = $%d", argIndex)
		args = append(args, contentID)
		argIndex++
		hasFilter = true
	}

	if dvdID != "" {
		trimmedDVDID := strings.TrimSpace(dvdID)
		if trimmedDVDID == "" {
			writeBadRequest(c, "dvd_id must not be blank")
			return
		}
		dvdContentIDs, err := resolveDVDContentIDs(ctx, trimmedDVDID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if len(dvdContentIDs) > 0 {
			whereClause += fmt.Sprintf(" AND content_id = ANY($%d)", argIndex)
			args = append(args, dvdContentIDs)
		} else {
			whereClause += fmt.Sprintf(" AND dvd_id ILIKE $%d", argIndex)
			args = append(args, "%"+strings.ToUpper(trimmedDVDID)+"%")
		}
		argIndex++
		hasFilter = true
	}

	// Name resolution filters (extracted to reduce duplication)
	var filterAdded bool
	argIndex, filterAdded = applyNameFilter(ctx, "derived_maker", "maker_id", makerID, makerName,
		[]string{"name_en", "name_ja"}, &whereClause, &args, argIndex)
	hasFilter = hasFilter || filterAdded

	argIndex, filterAdded = applyNameFilter(ctx, "derived_series", "series_id", seriesID, seriesName,
		[]string{"name_en", "name_ja"}, &whereClause, &args, argIndex)
	hasFilter = hasFilter || filterAdded

	argIndex, filterAdded = applyActressFilter(ctx, actressID, actressName, &whereClause, &args, argIndex)
	hasFilter = hasFilter || filterAdded

	argIndex, filterAdded = applyCategoryFilter(ctx, categoryID, categoryName, &whereClause, &args, argIndex)
	hasFilter = hasFilter || filterAdded

	argIndex, filterAdded = applyNameFilter(ctx, "derived_label", "label_id", labelID, labelName,
		[]string{"name_en", "name_ja"}, &whereClause, &args, argIndex)
	hasFilter = hasFilter || filterAdded

	// Direct filters
	if siteID > 0 {
		whereClause += fmt.Sprintf(" AND site_id = $%d", argIndex)
		args = append(args, siteID)
		argIndex++
		hasFilter = true
	}

	if yearFrom > 0 || yearTo > 0 {
		argIndex = appendYearDateRange(&whereClause, &args, argIndex, "release_date", yearFrom, yearTo)
		hasFilter = true
	}

	if runtimeMin > 0 {
		whereClause += fmt.Sprintf(" AND runtime_mins >= $%d", argIndex)
		args = append(args, runtimeMin)
		argIndex++
		hasFilter = true
	}
	if runtimeMax > 0 {
		whereClause += fmt.Sprintf(" AND runtime_mins <= $%d", argIndex)
		args = append(args, runtimeMax)
		argIndex++
		hasFilter = true
	}

	if releaseDateFrom != "" {
		whereClause += fmt.Sprintf(" AND release_date >= $%d::date", argIndex)
		args = append(args, releaseDateFrom)
		argIndex++
		hasFilter = true
	}
	if releaseDateTo != "" {
		whereClause += fmt.Sprintf(" AND release_date <= $%d::date", argIndex)
		args = append(args, releaseDateTo)
		argIndex++
		hasFilter = true
	}

	if serviceCode != "" {
		whereClause += fmt.Sprintf(" AND service_code = $%d", argIndex)
		args = append(args, serviceCode)
		argIndex++
		hasFilter = true
	}

	// Count
	totalCount := -1
	if shouldCountSearchTotal(includeTotal, random) {
		err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM derived_video "+whereClause, args...).Scan(&totalCount)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	if cursor.ContentID != "" {
		argIndex = appendVideoCursorFilter(&whereClause, &args, argIndex, cursor)
	}

	queryLimit := pageSize + 1
	selectQuery := fmt.Sprintf(`
		SELECT content_id, dvd_id, title_en, title_ja, runtime_mins, release_date,
			   jacket_thumb_url, site_id, service_code
		FROM derived_video
		%s
		%s
		LIMIT $%d OFFSET $%d
	`, whereClause, orderClause, argIndex, argIndex+1)
	args = append(args, queryLimit, offset)
	if random {
		selectQuery, args = randomSearchSQL(whereClause, args[:len(args)-2], argIndex, queryLimit, offset, rand.Float64())
	}

	rows, err := pool.Query(ctx, selectQuery, args...)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	videos := []Video{}
	for rows.Next() {
		v, err := scanVideoRow(rows)
		if err != nil {
			continue
		}
		videos = append(videos, v)
	}

	nextCursor := ""
	if len(videos) > pageSize {
		nextCursor = encodeVideoCursor(videos[pageSize-1])
		videos = videos[:pageSize]
	}

	for i := range videos {
		enrichVideoLight(&videos[i])
	}

	c.JSON(http.StatusOK, PaginatedResponse{
		Data:       videos,
		Page:       page,
		PageSize:   pageSize,
		TotalCount: totalCount,
		TotalPages: calculateTotalPages(totalCount, pageSize),
		NextCursor: nextCursor,
	})
}

func shouldCountSearchTotal(includeTotal bool, _ bool) bool {
	return includeTotal
}

func randomSearchSQL(whereClause string, filterArgs []interface{}, argIndex int, limit int, offset int, seed float64) (string, []interface{}) {
	seedArg := argIndex
	branchLimitArg := argIndex + 1
	limitArg := argIndex + 2
	offsetArg := argIndex + 3
	branchLimit := offset + limit
	args := append(append([]interface{}{}, filterArgs...), seed, branchLimit, limit, offset)
	sql := fmt.Sprintf(`
		WITH forward AS (
			SELECT content_id, dvd_id, title_en, title_ja, runtime_mins, release_date,
				   jacket_thumb_url, site_id, service_code, random_key, 0 AS random_branch
			FROM derived_video
			%s AND random_key >= $%d
			ORDER BY random_key ASC, content_id ASC
			LIMIT $%d
		),
		wrap AS (
			SELECT content_id, dvd_id, title_en, title_ja, runtime_mins, release_date,
				   jacket_thumb_url, site_id, service_code, random_key, 1 AS random_branch
			FROM derived_video
			%s AND random_key < $%d
			ORDER BY random_key ASC, content_id ASC
			LIMIT $%d
		)
		SELECT content_id, dvd_id, title_en, title_ja, runtime_mins, release_date,
			   jacket_thumb_url, site_id, service_code
		FROM (
			SELECT * FROM forward
			UNION ALL
			SELECT * FROM wrap
		) random_candidates
		ORDER BY random_branch ASC, random_key ASC, content_id ASC
		LIMIT $%d OFFSET $%d
	`, whereClause, seedArg, branchLimitArg, whereClause, seedArg, branchLimitArg, limitArg, offsetArg)
	return sql, args
}

// applyNameFilter resolves a *_name parameter to ID(s) and adds to WHERE clause.
// Handles both direct ID match and name-based resolution.
