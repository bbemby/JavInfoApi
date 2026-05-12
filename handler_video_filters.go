package main

import (
	"context"
	"fmt"
)

// applyNameFilter resolves a *_name parameter to ID(s) and adds to WHERE clause.
// Handles both direct ID match and name-based resolution.
func applyNameFilter(ctx context.Context, table, idColumn string, directID int, name string,
	searchCols []string, whereClause *string, args *[]interface{}, argIndex int) (int, bool) {

	if directID > 0 {
		*whereClause += fmt.Sprintf(" AND %s = $%d", idColumn, argIndex)
		*args = append(*args, directID)
		return argIndex + 1, true
	}

	if name == "" {
		return argIndex, false
	}

	ids, err := resolveIDs(ctx, table, name, searchCols...)
	if err != nil || len(ids) == 0 {
		return argIndex, false
	}

	clause := buildInClause("AND "+idColumn, ids, args, &argIndex)
	*whereClause += clause
	return argIndex, true
}

func resolveDVDContentIDs(ctx context.Context, dvdID string) ([]string, error) {
	normalized := normalizeDVDIDForLookup(dvdID)
	if normalized == "" {
		return nil, nil
	}

	contentIDs := make([]string, 0, 8)
	seen := make(map[string]bool)
	rows, err := pool.Query(ctx, `
		SELECT content_id
		FROM derived_video
		WHERE lower(replace(replace(replace(dvd_id, '-', ''), '_', ''), ' ', '')) = $1
		LIMIT 100
	`, normalized)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var contentID string
		if err := rows.Scan(&contentID); err != nil {
			return nil, err
		}
		if !seen[contentID] {
			seen[contentID] = true
			contentIDs = append(contentIDs, contentID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if fallback := contentIDFallbackFromDVDID(dvdID); fallback != "" && !seen[fallback] {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM derived_video WHERE content_id = $1)`, fallback).Scan(&exists); err != nil {
			return nil, err
		}
		if exists {
			contentIDs = append(contentIDs, fallback)
		}
	}
	return contentIDs, nil
}

// applyActressFilter resolves actress name/id to a subquery filter.

// applyActressFilter resolves actress name/id to a subquery filter.
func applyActressFilter(ctx context.Context, directID int, name string,
	whereClause *string, args *[]interface{}, argIndex int) (int, bool) {

	if directID > 0 {
		*whereClause += fmt.Sprintf(" AND content_id IN (SELECT content_id FROM derived_video_actress WHERE actress_id = $%d)", argIndex)
		*args = append(*args, directID)
		return argIndex + 1, true
	}

	if name == "" {
		return argIndex, false
	}

	ids, err := resolveIDs(ctx, "derived_actress", name, "name_romaji", "name_kanji", "name_kana")
	if err != nil || len(ids) == 0 {
		return argIndex, false
	}

	clause := buildInClause("AND content_id IN (SELECT content_id FROM derived_video_actress WHERE actress_id", ids, args, &argIndex)
	*whereClause += clause + ")"
	return argIndex, true
}

// applyCategoryFilter resolves category name/id to a subquery filter.

// applyCategoryFilter resolves category name/id to a subquery filter.
func applyCategoryFilter(ctx context.Context, directID int, name string,
	whereClause *string, args *[]interface{}, argIndex int) (int, bool) {

	if directID > 0 {
		*whereClause += fmt.Sprintf(" AND content_id IN (SELECT content_id FROM derived_video_category WHERE category_id = $%d)", argIndex)
		*args = append(*args, directID)
		return argIndex + 1, true
	}

	if name == "" {
		return argIndex, false
	}

	ids, err := resolveIDs(ctx, "derived_category", name, "name_en", "name_ja")
	if err != nil || len(ids) == 0 {
		return argIndex, false
	}

	clause := buildInClause("AND content_id IN (SELECT content_id FROM derived_video_category WHERE category_id", ids, args, &argIndex)
	*whereClause += clause + ")"
	return argIndex, true
}
