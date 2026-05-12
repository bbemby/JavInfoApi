package main

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

func batchGetVideos(c *gin.Context) {
	var req BatchIDsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ids is required and must not be empty"})
		return
	}
	if len(req.IDs) > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "maximum 100 ids per request"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	rows, err := pool.Query(ctx, `
		SELECT v.content_id, v.dvd_id, v.title_en, v.title_ja, v.comment_en, v.comment_ja,
			   v.runtime_mins, v.release_date, COALESCE(v.sample_url, t.url) as sample_url,
			   v.maker_id, v.label_id, v.series_id,
			   v.jacket_full_url, v.jacket_thumb_url, v.gallery_thumb_first, v.gallery_thumb_last,
			   v.site_id, v.service_code
		FROM derived_video v
		LEFT JOIN source_dmm_trailer t ON v.content_id = t.content_id
		WHERE v.content_id = ANY($1)
	`, req.IDs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	videos := []Video{}
	for rows.Next() {
		v, err := scanVideo(rows)
		if err != nil {
			continue
		}
		videos = append(videos, v)
	}

	// Batch load related data (much more efficient than per-video)
	loadRelatedDataBatch(ctx, videos)

	for i := range videos {
		enrichVideo(&videos[i])
	}

	c.JSON(http.StatusOK, videos)
}

func batchLookupVideos(c *gin.Context) {
	var req BatchDvdIDsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if len(req.DvdIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "dvd_ids is required and must not be empty"})
		return
	}
	if len(req.DvdIDs) > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "maximum 100 dvd_ids per request"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	// Normalize dvd_ids: lowercase, strip hyphens for matching
	normalizedIDs := make([]string, len(req.DvdIDs))
	for i, id := range req.DvdIDs {
		normalizedIDs[i] = normalizeDVDIDForLookup(id)
	}

	rows, err := pool.Query(ctx, `
		SELECT v.content_id, v.dvd_id, v.title_en, v.title_ja, v.comment_en, v.comment_ja,
			   v.runtime_mins, v.release_date, COALESCE(v.sample_url, t.url) as sample_url,
			   v.maker_id, v.label_id, v.series_id,
			   v.jacket_full_url, v.jacket_thumb_url, v.gallery_thumb_first, v.gallery_thumb_last,
			   v.site_id, v.service_code
		FROM derived_video v
		LEFT JOIN source_dmm_trailer t ON v.content_id = t.content_id
		WHERE LOWER(REPLACE(REPLACE(REPLACE(v.dvd_id, '-', ''), '_', ''), ' ', '')) = ANY($1)
	`, normalizedIDs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	videos := []Video{}
	for rows.Next() {
		v, err := scanVideo(rows)
		if err != nil {
			continue
		}
		videos = append(videos, v)
	}

	// Batch load related data
	loadRelatedDataBatch(ctx, videos)

	for i := range videos {
		enrichVideo(&videos[i])
	}

	// Find which normalized IDs were not matched by dvd_id
	matchedNorms := make(map[string]bool)
	for _, v := range videos {
		if v.DvdID != nil {
			matchedNorms[normalizeDVDIDForLookup(*v.DvdID)] = true
		}
	}

	// Collect unmatched IDs and try content_id fallback
	var unmatched []string
	for _, id := range req.DvdIDs {
		norm := normalizeDVDIDForLookup(id)
		if !matchedNorms[norm] {
			if fallback := contentIDFallbackFromDVDID(id); fallback != "" {
				unmatched = append(unmatched, fallback)
			}
		}
	}

	// Query content_id for unmatched
	if len(unmatched) > 0 {
		rows2, err := pool.Query(ctx, `
			SELECT v.content_id, v.dvd_id, v.title_en, v.title_ja, v.comment_en, v.comment_ja,
				   v.runtime_mins, v.release_date, COALESCE(v.sample_url, t.url) as sample_url,
				   v.maker_id, v.label_id, v.series_id,
				   v.jacket_full_url, v.jacket_thumb_url, v.gallery_thumb_first, v.gallery_thumb_last,
				   v.site_id, v.service_code
			FROM derived_video v
			LEFT JOIN source_dmm_trailer t ON v.content_id = t.content_id
			WHERE v.content_id = ANY($1)
		`, unmatched)
		if err == nil {
			defer rows2.Close()
			for rows2.Next() {
				v, err := scanVideo(rows2)
				if err != nil {
					continue
				}
				videos = append(videos, v)
			}
		}
	}

	// Build result map keyed by normalized dvd_id for easy lookup
	result := make(map[string]Video)
	for _, v := range videos {
		if v.DvdID != nil {
			// Use the original dvd_id from the database as the key
			result[*v.DvdID] = v
		}
	}

	c.JSON(http.StatusOK, result)
}
