package main

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// javInfoFieldSource tags catalog-sourced field values in the supplement layer.
//
// Once a 鸡源 movie is matched to a local catalog (GAV info / derived_video)
// row, the catalog is the authoritative source of its metadata: a field is only
// a real gap when the catalog ALSO lacks it. Surfacing the catalog as a virtual
// "javinfo" source keeps the diagnostics drawer and the movie list from
// reporting a fully-matched movie as "everything missing" merely because no 蛋源
// detail job has copied the fields into the supplement scratch store.
const javInfoFieldSource = "javinfo"

// Catalog-presence predicates for the supplement movie filters. A matched movie
// already owns whatever the local catalog has, so the missing_* filters must
// treat such a field as present. Each keys on sm.matched_content_id (NULL for
// unmatched rows -> EXISTS is false -> supplement-only rows are unaffected).
const (
	catalogHasCoverSQL = `EXISTS (SELECT 1 FROM derived_video dv WHERE dv.content_id = sm.matched_content_id ` +
		`AND COALESCE(NULLIF(dv.jacket_thumb_url, ''), NULLIF(dv.jacket_full_url, '')) IS NOT NULL)`
	catalogHasRuntimeSQL = `EXISTS (SELECT 1 FROM derived_video dv WHERE dv.content_id = sm.matched_content_id ` +
		`AND dv.runtime_mins IS NOT NULL AND dv.runtime_mins > 0)`
	catalogHasMakerSQL = `EXISTS (SELECT 1 FROM derived_video dv JOIN derived_maker mk ON mk.id = dv.maker_id ` +
		`WHERE dv.content_id = sm.matched_content_id AND COALESCE(NULLIF(mk.name_ja, ''), NULLIF(mk.name_en, '')) IS NOT NULL)`
	catalogHasCategoriesSQL = `EXISTS (SELECT 1 FROM derived_video_category vc JOIN derived_category cat ON cat.id = vc.category_id ` +
		`WHERE vc.content_id = sm.matched_content_id AND COALESCE(NULLIF(cat.name_ja, ''), NULLIF(cat.name_en, '')) IS NOT NULL)`
)

// javInfoCatalogFields holds a matched catalog video's fields in the same string
// formats the supplement field store uses (runtime as int text, category_names
// as a JSON array string, release_date as YYYY-MM-DD).
type javInfoCatalogFields struct {
	Title         string
	ReleaseDate   string
	RuntimeMins   string
	CoverURL      string
	CoverThumbURL string
	MakerName     string
	LabelName     string
	SeriesName    string
	CategoryNames string
	SampleURL     string
}

func (f javInfoCatalogFields) isEmpty() bool {
	return f == javInfoCatalogFields{}
}

// loadJavInfoCatalogFields batch-loads catalog fields for the given matched
// content_ids in a single query. Ids without a catalog row are simply absent
// from the returned map.
func loadJavInfoCatalogFields(ctx context.Context, contentIDs []string) (map[string]javInfoCatalogFields, error) {
	ids := uniqueNonEmptyStrings(contentIDs)
	out := map[string]javInfoCatalogFields{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := pool.Query(ctx, `
		SELECT v.content_id, v.title_ja, v.title_en, v.release_date, v.runtime_mins,
		       v.jacket_full_url, v.jacket_thumb_url, v.sample_url,
		       COALESCE(NULLIF(mk.name_ja, ''), NULLIF(mk.name_en, '')) AS maker_name,
		       COALESCE(NULLIF(lb.name_ja, ''), NULLIF(lb.name_en, '')) AS label_name,
		       COALESCE(NULLIF(sr.name_ja, ''), NULLIF(sr.name_en, '')) AS series_name,
		       ARRAY_REMOVE(ARRAY_AGG(DISTINCT COALESCE(NULLIF(cat.name_ja, ''), NULLIF(cat.name_en, ''))), NULL) AS category_names
		FROM derived_video v
		LEFT JOIN derived_maker mk ON mk.id = v.maker_id
		LEFT JOIN derived_label lb ON lb.id = v.label_id
		LEFT JOIN derived_series sr ON sr.id = v.series_id
		LEFT JOIN derived_video_category vc ON vc.content_id = v.content_id
		LEFT JOIN derived_category cat ON cat.id = vc.category_id
		WHERE v.content_id = ANY($1::text[])
		GROUP BY v.content_id, v.title_ja, v.title_en, v.release_date, v.runtime_mins,
		         v.jacket_full_url, v.jacket_thumb_url, v.sample_url, maker_name, label_name, series_name
	`, ids)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			contentID                        string
			titleJa, titleEn                 *string
			releaseDate                      *time.Time
			runtime                          *int
			coverFull, coverThumb, sampleURL *string
			makerName, labelName, seriesName *string
			categories                       []string
		)
		if err := rows.Scan(&contentID, &titleJa, &titleEn, &releaseDate, &runtime,
			&coverFull, &coverThumb, &sampleURL, &makerName, &labelName, &seriesName, &categories); err != nil {
			return out, err
		}
		fields := javInfoCatalogFields{
			Title:         firstNonEmptyString(derefString(titleJa), derefString(titleEn)),
			CoverURL:      derefString(coverFull),
			CoverThumbURL: firstNonEmptyString(derefString(coverThumb), derefString(coverFull)),
			SampleURL:     derefString(sampleURL),
			MakerName:     derefString(makerName),
			LabelName:     derefString(labelName),
			SeriesName:    derefString(seriesName),
		}
		if releaseDate != nil {
			fields.ReleaseDate = releaseDate.Format("2006-01-02")
		}
		if runtime != nil && *runtime > 0 {
			fields.RuntimeMins = strconv.Itoa(*runtime)
		}
		if names := uniqueNonEmptyStrings(categories); len(names) > 0 {
			if raw, err := json.Marshal(names); err == nil {
				fields.CategoryNames = string(raw)
			}
		}
		out[contentID] = fields
	}
	return out, rows.Err()
}

// catalogFieldValues renders the catalog fields as supplement field values
// tagged source "javinfo", matching the field names the supplement store and
// the diagnostics drawer expect.
func catalogFieldValues(f javInfoCatalogFields) []SupplementMovieFieldValue {
	fetchedAt := time.Now().UTC()
	values := []SupplementMovieFieldValue{}
	add := func(name, value string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		values = append(values, SupplementMovieFieldValue{
			FieldName:  name,
			FieldValue: value,
			Source:     javInfoFieldSource,
			Confidence: 1.0,
			FetchedAt:  fetchedAt,
		})
	}
	add("title", f.Title)
	add("release_date", f.ReleaseDate)
	add("runtime_mins", f.RuntimeMins)
	add("cover_url", f.CoverURL)
	add("cover_thumb_url", f.CoverThumbURL)
	add("maker_name", f.MakerName)
	add("label_name", f.LabelName)
	add("series_name", f.SeriesName)
	add("category_names", f.CategoryNames)
	add("sample_movie_url", f.SampleURL)
	return values
}

// fillSummaryFromCatalog fills a movie summary's empty display fields from the
// matched catalog row. It only fills gaps, so a value already provided by the
// 鸡源/蛋源 layer (e.g. an http cover URL) is preserved.
func fillSummaryFromCatalog(m *SupplementMovieSummary, f javInfoCatalogFields) {
	if !hasString(m.CoverURL) {
		m.CoverURL = stringValue(f.CoverURL)
	}
	if !hasString(m.CoverThumbURL) {
		m.CoverThumbURL = stringValue(f.CoverThumbURL)
	}
	if !hasString(m.RuntimeMins) {
		m.RuntimeMins = stringValue(f.RuntimeMins)
	}
	if !hasString(m.MakerName) {
		m.MakerName = stringValue(f.MakerName)
	}
	if !hasString(m.LabelName) {
		m.LabelName = stringValue(f.LabelName)
	}
	if !hasString(m.SeriesName) {
		m.SeriesName = stringValue(f.SeriesName)
	}
	if !hasString(m.CategoryNames) {
		m.CategoryNames = stringValue(f.CategoryNames)
	}
}

// applyJavInfoCatalogToSummaries overlays the local catalog onto the matched
// movies in a list page so already-owned metadata is reported as present
// instead of as a gap. Best-effort: a catalog read failure leaves the
// supplement-only view untouched rather than failing the whole list.
func applyJavInfoCatalogToSummaries(ctx context.Context, movies []SupplementMovieSummary) error {
	ids := make([]string, 0, len(movies))
	for _, m := range movies {
		if m.MatchedContentID != nil {
			ids = append(ids, *m.MatchedContentID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	catalog, err := loadJavInfoCatalogFields(ctx, ids)
	if err != nil {
		return err
	}
	for i := range movies {
		if movies[i].MatchedContentID == nil {
			continue
		}
		fields, ok := catalog[strings.TrimSpace(*movies[i].MatchedContentID)]
		if !ok || fields.isEmpty() {
			continue
		}
		fillSummaryFromCatalog(&movies[i], fields)
	}
	return nil
}

// applyJavInfoToSources overlays the matched catalog onto a single movie's
// diagnostics. Each field keeps its true provenance: a 蛋源 that actually
// fetched the field stays shown as that source, and the catalog (来源=JavInfo)
// only fills the fields no 蛋源 provided. A field is a real gap only when
// neither the catalog nor any 蛋源 has it.
func applyJavInfoToSources(ctx context.Context, result *SupplementMovieSources) error {
	if result.Movie.MatchedContentID == nil {
		return nil
	}
	contentID := strings.TrimSpace(*result.Movie.MatchedContentID)
	if contentID == "" {
		return nil
	}
	catalog, err := loadJavInfoCatalogFields(ctx, []string{contentID})
	if err != nil {
		return err
	}
	fields, ok := catalog[contentID]
	if !ok || fields.isEmpty() {
		return nil
	}
	javValues := catalogFieldValues(fields)
	result.FieldValues = append(result.FieldValues, javValues...)
	result.ChosenFields = mergeCatalogIntoChosen(result.ChosenFields, javValues)
	fillSummaryFromCatalog(&result.Movie, fields)
	return nil
}

// mergeCatalogIntoChosen adds the catalog (javinfo) field values into the chosen
// set without clobbering a field a 蛋源 already provided: where a 蛋源 has a
// value its source is preserved, and catalog values only fill the remaining
// gaps. This keeps the 来源 column truthful per field.
func mergeCatalogIntoChosen(chosen []SupplementMovieFieldValue, javValues []SupplementMovieFieldValue) []SupplementMovieFieldValue {
	chosenIdx := map[string]int{}
	for i, c := range chosen {
		chosenIdx[c.FieldName] = i
	}
	for _, jv := range javValues {
		if idx, ok := chosenIdx[jv.FieldName]; ok {
			if strings.TrimSpace(chosen[idx].FieldValue) != "" {
				continue // a 蛋源 already provided this field — keep its real source
			}
			chosen[idx] = jv
			continue
		}
		chosen = append(chosen, jv)
		chosenIdx[jv.FieldName] = len(chosen) - 1
	}
	return chosen
}

func uniqueNonEmptyStrings(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
