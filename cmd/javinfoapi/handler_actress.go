package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

func listActresses(c *gin.Context) {
	q := c.Query("q")
	page, pageSize, ok := parsePaginationParams(c, 20, 100)
	if !ok {
		return
	}
	hasValidAvatar, ok := parseBoolQuery(c, "has_valid_avatar", false)
	if !ok {
		return
	}
	offset := (page - 1) * pageSize

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	whereClause := "WHERE 1=1"
	args := []interface{}{}
	argIndex := 1

	if q != "" {
		whereClause += fmt.Sprintf(" AND (a.name_romaji ILIKE $%d OR a.name_kanji ILIKE $%d OR a.name_kana ILIKE $%d)", argIndex, argIndex+1, argIndex+2)
		searchPattern := "%" + q + "%"
		args = append(args, searchPattern, searchPattern, searchPattern)
		argIndex += 3
	}
	overrideJoin := actressAvatarOverrideJoinSQL("a", actressAvatarOverrideAlias)
	healthJoin := ""
	// countsJoin only matters for the COUNT(*) query; the list query already
	// LEFT JOINs derived_actress_video_counts (alias avc) on its own.
	countsJoin := ""
	if hasValidAvatar {
		healthJoin = actressAvatarHealthJoinSQL("a", actressAvatarOverrideAlias, actressAvatarHealthAlias)
		whereClause += " AND " + actressValidAvatarWhereSQL("a", actressAvatarOverrideAlias, actressAvatarHealthAlias)
		// Discovery page: also hide actresses with at most one movie.
		// ebooks are already excluded from avc.movie_count (see migration 011).
		countsJoin = "LEFT JOIN derived_actress_video_counts avc ON avc.actress_id = a.id"
		whereClause += " AND COALESCE(avc.movie_count, 0) > 1"
	}

	var totalCount int
	err := pool.QueryRow(ctx, fmt.Sprintf(`
		SELECT COUNT(*)
		FROM derived_actress a
		%s
		%s
		%s
		%s
	`, overrideJoin, healthJoin, countsJoin, whereClause), args...).Scan(&totalCount)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	args = append(args, pageSize, offset)
	rows, err := pool.Query(ctx, listActressesSelectSQL(whereClause, overrideJoin, healthJoin, argIndex), args...)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	actresses := []ActressWithCount{}
	for rows.Next() {
		var a ActressWithCount
		if err := rows.Scan(&a.ID, &a.NameRomaji, &a.NameKanji, &a.NameKana, &a.ImageURL, &a.MovieCount); err == nil {
			actresses = append(actresses, a)
		}
	}

	c.JSON(http.StatusOK, PaginatedResponse{
		Data:       actresses,
		Page:       page,
		PageSize:   pageSize,
		TotalCount: totalCount,
		TotalPages: calculateTotalPages(totalCount, pageSize),
	})
}

func listActressesSelectSQL(whereClause string, overrideJoin string, healthJoin string, argIndex int) string {
	if whereClause == "WHERE 1=1" && overrideJoin == "" && healthJoin == "" {
		return fmt.Sprintf(`
			SELECT a.id, a.name_romaji, a.name_kanji, a.name_kana, %s,
				   avc.movie_count
			FROM derived_actress_video_counts avc
			JOIN derived_actress a ON a.id = avc.actress_id
			ORDER BY avc.movie_count DESC, avc.sort_name ASC, avc.actress_id ASC
			LIMIT $%d OFFSET $%d
		`, effectiveActressImageSQL("a", actressAvatarOverrideAlias), argIndex, argIndex+1)
	}
	return fmt.Sprintf(`
		SELECT a.id, a.name_romaji, a.name_kanji, a.name_kana, %s,
			   COALESCE(avc.movie_count, 0)
		FROM derived_actress a
		LEFT JOIN derived_actress_video_counts avc ON avc.actress_id = a.id
		%s
		%s
		%s
		ORDER BY COALESCE(avc.movie_count, 0) DESC,
				 COALESCE(avc.sort_name, lower(COALESCE(NULLIF(a.name_romaji, ''), NULLIF(a.name_kanji, ''), NULLIF(a.name_kana, ''), a.id::text))) ASC,
				 a.id ASC
		LIMIT $%d OFFSET $%d
	`, effectiveActressImageSQL("a", actressAvatarOverrideAlias), overrideJoin, healthJoin, whereClause, argIndex, argIndex+1)
}

func getActress(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id must be a positive integer"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	var a Actress
	err = pool.QueryRow(ctx, getActressSelectSQL(), id).Scan(&a.ID, &a.NameRomaji, &a.NameKanji, &a.NameKana, &a.ImageURL, &a.MovieCount)

	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "actress not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, a)
}

func getActressSelectSQL() string {
	return fmt.Sprintf(`
		SELECT a.id, a.name_romaji, a.name_kanji, a.name_kana, %s
			   , COALESCE(avc.movie_count, 0)
		FROM derived_actress a
		%s
		LEFT JOIN derived_actress_video_counts avc ON avc.actress_id = a.id
		WHERE a.id = $1
	`, effectiveActressImageSQL("a", actressAvatarOverrideAlias), actressAvatarOverrideJoinSQL("a", actressAvatarOverrideAlias))
}

func getActressVideos(c *gin.Context) {
	if c.Query("include_supplement") == "1" {
		getResolvedActressVideos(c)
		return
	}

	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id must be a positive integer"})
		return
	}

	page, pageSize, ok := parsePaginationParams(c, 20, 100)
	if !ok {
		return
	}
	includeTotal, ok := parseIncludeTotal(c)
	if !ok {
		return
	}
	serviceCode := c.Query("service_code")
	_, yearFrom, yearTo, ok := parseYearFilters(c)
	if !ok {
		return
	}
	makerID, ok := parsePositiveQueryFilter(c, "maker_id")
	if !ok {
		return
	}
	makerName := c.Query("maker_name")
	categoryID, ok := parsePositiveQueryFilter(c, "category_id")
	if !ok {
		return
	}
	categoryName := c.Query("category_name")
	sortBy := c.Query("sort_by")

	offset := (page - 1) * pageSize

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	whereClause := "WHERE va.actress_id = $1"
	args := []interface{}{id}
	argIndex := 2

	if serviceCode != "" {
		whereClause += fmt.Sprintf(" AND v.service_code = $%d", argIndex)
		args = append(args, serviceCode)
		argIndex++
	}

	if yearFrom > 0 || yearTo > 0 {
		argIndex = appendYearDateRange(&whereClause, &args, argIndex, "v.release_date", yearFrom, yearTo)
	}

	// Use helper for maker name resolution
	argIndex, _ = applyNameFilter(ctx, "derived_maker", "v.maker_id", makerID, makerName,
		[]string{"name_en", "name_ja"}, &whereClause, &args, argIndex)

	argIndex, _ = applyCategoryFilter(ctx, categoryID, categoryName, &whereClause, &args, argIndex)

	totalCount := -1
	if shouldCountActressVideosTotal(includeTotal) {
		countQuery := actressVideosCountSQL(whereClause, includeTotal)
		err = pool.QueryRow(ctx, countQuery, args...).Scan(&totalCount)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	// Sort
	orderClause, ok := parseSortClauseStrict(c, sortBy, "v.")
	if !ok {
		return
	}

	args = append(args, pageSize, offset)
	rows, err := pool.Query(ctx, fmt.Sprintf(`
		SELECT v.content_id, v.dvd_id, v.title_en, v.title_ja, v.runtime_mins, v.release_date,
			   v.jacket_thumb_url, v.site_id, v.service_code
		FROM derived_video v
		JOIN derived_video_actress va ON v.content_id = va.content_id
		%s
		%s
		LIMIT $%d OFFSET $%d
	`, whereClause, orderClause, argIndex, argIndex+1), args...)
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

	for i := range videos {
		enrichVideoLight(&videos[i])
	}

	c.JSON(http.StatusOK, PaginatedResponse{
		Data:       videos,
		Page:       page,
		PageSize:   pageSize,
		TotalCount: totalCount,
		TotalPages: calculateTotalPages(totalCount, pageSize),
	})
}

func shouldCountActressVideosTotal(includeTotal bool) bool {
	return includeTotal
}

func actressVideosCountSQL(whereClause string, includeTotal bool) string {
	if !shouldCountActressVideosTotal(includeTotal) {
		return ""
	}
	return "SELECT COUNT(*) FROM derived_video_actress va JOIN derived_video v ON va.content_id = v.content_id " + whereClause
}

func getResolvedActressVideos(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id must be a positive integer"})
		return
	}

	page, pageSize, ok := parsePaginationParams(c, 20, 100)
	if !ok {
		return
	}
	includeTotal, ok := parseIncludeTotal(c)
	if !ok {
		return
	}
	serviceCode := c.Query("service_code")
	year, _, _, ok := parseYearFilters(c)
	if !ok {
		return
	}
	sortBy := c.Query("sort_by")

	unsupported := []string{"maker_id", "maker_name", "category_id", "category_name"}
	for _, key := range unsupported {
		if c.Query(key) != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": key + " is not supported with include_supplement=1 in the MVP"})
			return
		}
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	repo := newSupplementRepository(pool)
	videos, totalCount, err := repo.ListResolvedActressVideos(ctx, ResolvedActressVideoQuery{
		ActressID:    id,
		Page:         page,
		PageSize:     pageSize,
		ServiceCode:  serviceCode,
		Year:         year,
		SortBy:       sortBy,
		IncludeTotal: includeTotal,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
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
	})
}

func batchActressVideos(c *gin.Context) {
	var req BatchActressVideosRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ids is required and must not be empty"})
		return
	}
	if len(req.IDs) > 20 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "maximum 20 actress ids per request"})
		return
	}

	page := req.Page
	if page < 1 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	offset := (page - 1) * pageSize

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	type ActressVideosResult struct {
		TotalCount int     `json:"total_count"`
		Videos     []Video `json:"videos"`
	}

	result := make(map[string]ActressVideosResult)

	// Use goroutines for parallelism
	type resultEntry struct {
		key   string
		value ActressVideosResult
	}

	ch := make(chan resultEntry, len(req.IDs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)

	for _, actressID := range req.IDs {
		wg.Add(1)
		go func(aid int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			var totalCount int
			err := pool.QueryRow(ctx,
				"SELECT COUNT(*) FROM derived_video_actress WHERE actress_id = $1", aid,
			).Scan(&totalCount)
			if err != nil {
				return
			}

			rows, err := pool.Query(ctx, `
				SELECT v.content_id, v.dvd_id, v.title_en, v.title_ja, v.runtime_mins, v.release_date,
					   v.jacket_thumb_url, v.site_id, v.service_code
				FROM derived_video v
				JOIN derived_video_actress va ON v.content_id = va.content_id
				WHERE va.actress_id = $1
				ORDER BY v.release_date DESC NULLS LAST, v.content_id DESC
				LIMIT $2 OFFSET $3
			`, aid, pageSize, offset)
			if err != nil {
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

			for i := range videos {
				enrichVideoLight(&videos[i])
			}

			ch <- resultEntry{
				key: strconv.Itoa(aid),
				value: ActressVideosResult{
					TotalCount: totalCount,
					Videos:     videos,
				},
			}
		}(actressID)
	}

	go func() {
		wg.Wait()
		close(ch)
	}()

	for entry := range ch {
		result[entry.key] = entry.value
	}

	c.JSON(http.StatusOK, result)
}
