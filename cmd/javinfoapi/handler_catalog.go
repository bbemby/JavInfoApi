package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

func catalogVideoSourceSQL() string {
	return `
		SELECT
			v.content_id,
			COALESCE(rv.dvd_id, v.dvd_id) AS dvd_id,
			rv.canonical_number,
			COALESCE(rv.title_en, v.title_en) AS title_en,
			COALESCE(rv.title_ja, v.title_ja) AS title_ja,
			COALESCE(rv.runtime_mins, v.runtime_mins) AS runtime_mins,
			COALESCE(rv.release_date, v.release_date) AS release_date,
			COALESCE(rv.jacket_thumb_url, v.jacket_thumb_url) AS jacket_thumb_url,
			COALESCE(rv.jacket_full_url, v.jacket_full_url) AS jacket_full_url,
			COALESCE(rv.sample_url, v.sample_url) AS sample_url,
			score_field.score,
			v.service_code,
			'r18'::text AS data_origin,
			rv.supplement_movie_id
		FROM derived_video v
		LEFT JOIN resolved_videos rv ON rv.resolved_id = 'r18:' || v.content_id
		LEFT JOIN LATERAL (
			SELECT CASE
				WHEN trim(field_value) ~ '^[0-9]+([.][0-9]+)?$'
				THEN trim(field_value)::double precision
			END AS score
			FROM supplement_movie_field_values
			WHERE supplement_movie_id = rv.supplement_movie_id AND field_name = 'score'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) score_field ON rv.supplement_movie_id IS NOT NULL
		WHERE v.service_code IS NULL OR v.service_code <> 'ebook'

		UNION ALL

		SELECT
			'supp:' || sm.id::text AS content_id,
			CASE
				WHEN sm.canonical_number ~ '^FC2PPV[0-9]+$' THEN regexp_replace(sm.canonical_number, '^FC2PPV([0-9]+)$', 'FC2-PPV-\1')
				WHEN sm.canonical_number ~ '^[A-Z]+[0-9].*$' THEN regexp_replace(sm.canonical_number, '^([A-Z]+)([0-9].*)$', '\1-\2')
				ELSE sm.canonical_number
			END AS dvd_id,
			sm.canonical_number,
			NULL::text AS title_en,
			COALESCE(title_field.field_value, sm.title) AS title_ja,
			NULLIF(substring(runtime_field.field_value from '^[[:space:]]*([0-9]+)'), '')::integer AS runtime_mins,
			COALESCE(CASE WHEN release_field.field_value ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN substring(release_field.field_value from '^([0-9]{4}-[0-9]{2}-[0-9]{2})')::date ELSE NULL END, sm.release_date) AS release_date,
			COALESCE(cover_thumb_field.field_value, cover_field.field_value, sm.cover_url) AS jacket_thumb_url,
			COALESCE(cover_field.field_value, sm.cover_url) AS jacket_full_url,
			sample_field.field_value AS sample_url,
			score_field.score,
			'supplement'::text AS service_code,
			'supplement'::text AS data_origin,
			sm.id AS supplement_movie_id
		FROM supplement_movies sm
		LEFT JOIN LATERAL (
			SELECT field_value
			FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'title'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) title_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value
			FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'runtime_mins'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) runtime_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value
			FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'release_date'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) release_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value
			FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'cover_url'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) cover_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value
			FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'cover_thumb_url'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) cover_thumb_field ON true
		LEFT JOIN LATERAL (
			SELECT field_value
			FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'sample_movie_url'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) sample_field ON true
		LEFT JOIN LATERAL (
			SELECT CASE
				WHEN trim(field_value) ~ '^[0-9]+([.][0-9]+)?$'
				THEN trim(field_value)::double precision
			END AS score
			FROM supplement_movie_field_values
			WHERE supplement_movie_id = sm.id AND field_name = 'score'
			ORDER BY confidence DESC, fetched_at DESC
			LIMIT 1
		) score_field ON true
		WHERE sm.matched_content_id IS NULL
		  AND COALESCE(sm.status, '') <> 'manual_ignored'
		  AND COALESCE(sm.match_status, '') <> 'manual_ignored'
	`
}

func catalogVideoDetailSQL() string {
	return fmt.Sprintf(`
		WITH catalog_videos AS (%s)
		SELECT cv.content_id, cv.dvd_id, cv.canonical_number, cv.title_en, cv.title_ja,
		       cv.runtime_mins, cv.release_date, cv.jacket_thumb_url, cv.jacket_full_url,
		       cv.sample_url, cv.score, cv.service_code, cv.data_origin, cv.supplement_movie_id,
		       v.comment_en, v.comment_ja, v.maker_id, v.label_id, v.series_id,
		       v.gallery_thumb_first, v.gallery_thumb_last, COALESCE(v.site_id, 0)
		FROM catalog_videos cv
		LEFT JOIN derived_video v
		  ON cv.data_origin = 'r18' AND v.content_id = cv.content_id
		WHERE cv.content_id = $1
	`, catalogVideoSourceSQL())
}

func catalogVideosCountSQL(whereClause string, includeTotal bool) string {
	if !includeTotal {
		return ""
	}
	return fmt.Sprintf(`
		WITH catalog_videos AS (%s)
		SELECT COUNT(*) FROM catalog_videos %s
	`, catalogVideoSourceSQL(), whereClause)
}

func catalogOrderClause(sortBy string, randomSeed string) (string, error) {
	sortBy = strings.TrimSpace(sortBy)
	if sortBy == "" {
		return "ORDER BY release_date DESC NULLS LAST, content_id DESC", nil
	}

	clauses := []string{}
	hasContentID := false
	for _, rawPart := range strings.Split(sortBy, ",") {
		parts := strings.SplitN(strings.TrimSpace(rawPart), ":", 2)
		field := strings.TrimSpace(parts[0])
		if field == "" {
			return "", fmt.Errorf("invalid sort field")
		}
		direction := "ASC"
		if len(parts) == 2 {
			direction = strings.ToUpper(strings.TrimSpace(parts[1]))
		}
		if direction != "ASC" && direction != "DESC" {
			return "", fmt.Errorf("invalid sort direction")
		}

		expression := field
		nulls := " NULLS LAST"
		switch field {
		case "release_date", "dvd_id", "title_en", "title_ja", "runtime_mins", "score":
		case "title":
			expression = "COALESCE(NULLIF(title_ja, ''), NULLIF(title_en, ''), NULLIF(dvd_id, ''), content_id)"
		case "content_id":
			hasContentID = true
			nulls = ""
		case "random":
			seedHash := sha256.Sum256([]byte(randomSeed))
			expression = fmt.Sprintf("md5(content_id || ':%x')", seedHash[:])
			nulls = ""
		default:
			return "", fmt.Errorf("invalid sort field")
		}
		clauses = append(clauses, fmt.Sprintf("%s %s%s", expression, direction, nulls))
	}
	if !hasContentID {
		clauses = append(clauses, "content_id ASC")
	}
	return "ORDER BY " + strings.Join(clauses, ", "), nil
}

func listCatalogVideos(c *gin.Context) {
	page, pageSize, ok := parsePaginationParams(c, 20, 100)
	if !ok {
		return
	}
	includeTotal, ok := parseIncludeTotal(c)
	if !ok {
		return
	}
	orderClause, err := catalogOrderClause(c.Query("sort_by"), c.Query("random_seed"))
	if err != nil {
		writeBadRequest(c, err.Error())
		return
	}

	whereClause := "WHERE 1=1"
	args := []interface{}{}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		whereClause += " AND (content_id ILIKE $1 OR dvd_id ILIKE $1 OR title_en ILIKE $1 OR title_ja ILIKE $1)"
		args = append(args, "%"+q+"%")
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	totalCount := -1
	if countSQL := catalogVideosCountSQL(whereClause, includeTotal); countSQL != "" {
		if err := pool.QueryRow(ctx, countSQL, args...).Scan(&totalCount); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	limitArg := len(args) + 1
	offsetArg := limitArg + 1
	queryArgs := append(append([]interface{}{}, args...), pageSize, (page-1)*pageSize)
	rows, err := pool.Query(ctx, fmt.Sprintf(`
		WITH catalog_videos AS (%s)
		SELECT content_id, dvd_id, canonical_number, title_en, title_ja, runtime_mins,
		       release_date, jacket_thumb_url, jacket_full_url, sample_url,
		       score, service_code, data_origin, supplement_movie_id
		FROM catalog_videos
		%s
		%s
		LIMIT $%d OFFSET $%d
	`, catalogVideoSourceSQL(), whereClause, orderClause, limitArg, offsetArg), queryArgs...)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	videos := []Video{}
	for rows.Next() {
		video, _, err := scanCatalogVideoRow(rows)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		enrichVideoLight(&video)
		videos = append(videos, video)
	}
	if err := rows.Err(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, PaginatedResponse{
		Data:       videos,
		Page:       page,
		PageSize:   pageSize,
		TotalCount: totalCount,
		TotalPages: calculateTotalPages(totalCount, pageSize),
	})
}

func getCatalogVideo(c *gin.Context) {
	catalogID := strings.TrimSpace(c.Param("catalog_id"))
	if catalogID == "" {
		writeBadRequest(c, "catalog_id is required")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()

	row := pool.QueryRow(ctx, catalogVideoDetailSQL(), catalogID)
	video, supplementID, err := scanCatalogVideoDetailRow(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "catalog video not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if video.DataOrigin == "r18" {
		loadRelatedData(ctx, &video)
		loadVideoSupplementFields(ctx, &video)
	} else if supplementID != nil {
		loadSupplementCatalogDetail(ctx, &video, *supplementID)
	}
	enrichVideo(&video)
	c.JSON(http.StatusOK, video)
}

func scanCatalogVideoRow(row pgx.Row) (Video, *int64, error) {
	var video Video
	var releaseDate interface{}
	var serviceCode *string
	var supplementID *int64
	err := row.Scan(
		&video.ContentID, &video.DvdID, &video.CanonicalNumber,
		&video.TitleEn, &video.TitleJa, &video.RuntimeMins,
		&releaseDate, &video.JacketThumbURL, &video.JacketFullURL,
		&video.SampleURL, &video.Score, &serviceCode, &video.DataOrigin, &supplementID,
	)
	if err != nil {
		return video, nil, err
	}
	video.ResolvedID = video.ContentID
	if serviceCode != nil {
		video.ServiceCode = *serviceCode
	}
	if releaseDate != nil {
		if value, ok := releaseDate.(time.Time); ok {
			formatted := value.Format("2006-01-02")
			video.ReleaseDate = &formatted
		}
	}
	return video, supplementID, nil
}

func scanCatalogVideoDetailRow(row pgx.Row) (Video, *int64, error) {
	var video Video
	var releaseDate interface{}
	var serviceCode *string
	var supplementID *int64
	err := row.Scan(
		&video.ContentID, &video.DvdID, &video.CanonicalNumber,
		&video.TitleEn, &video.TitleJa, &video.RuntimeMins,
		&releaseDate, &video.JacketThumbURL, &video.JacketFullURL,
		&video.SampleURL, &video.Score, &serviceCode, &video.DataOrigin, &supplementID,
		&video.CommentEn, &video.CommentJa, &video.MakerID, &video.LabelID,
		&video.SeriesID, &video.GalleryFirst, &video.GalleryLast, &video.SiteID,
	)
	if err != nil {
		return video, nil, err
	}
	video.ResolvedID = video.ContentID
	if serviceCode != nil {
		video.ServiceCode = *serviceCode
	}
	if releaseDate != nil {
		if value, ok := releaseDate.(time.Time); ok {
			formatted := value.Format("2006-01-02")
			video.ReleaseDate = &formatted
		}
	}
	return video, supplementID, nil
}

func loadSupplementCatalogDetail(ctx context.Context, video *Video, supplementID int64) {
	rows, err := pool.Query(ctx, `
		SELECT local_actress_id, actress_name
		FROM supplement_movie_actresses
		WHERE supplement_movie_id = $1
		ORDER BY ordinality NULLS LAST, actress_name
	`, supplementID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id *int
			var name string
			if rows.Scan(&id, &name) == nil {
				actress := Actress{NameKanji: stringValue(name)}
				if id != nil {
					actress.ID = *id
				}
				video.Actresses = append(video.Actresses, actress)
			}
		}
	}

	fields, err := loadSupplementFieldCandidates(ctx, supplementID)
	if err != nil {
		return
	}
	applySupplementResolvedFields(video, fields)
	resolver := NewFieldResolverFromRegistry(DefaultSourceRegistry())
	resolved := resolver.Resolve("category_names", "", fields["category_names"])
	var names []string
	if json.Unmarshal([]byte(resolved.Value), &names) != nil {
		return
	}
	for index, name := range names {
		video.Categories = append(video.Categories, Category{
			ID:     -(index + 1),
			NameEn: name,
		})
	}
}
