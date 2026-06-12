package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestParseSortPartsRejectsInvalidFieldAndDirection(t *testing.T) {
	if _, err := parseSortParts("release_date:sideways"); err == nil {
		t.Fatal("parseSortParts accepted invalid direction")
	}
	if _, err := parseSortParts("drop_table:desc"); err == nil {
		t.Fatal("parseSortParts accepted invalid field")
	}

	parts, err := parseSortParts("release_date:desc,content_id:asc")
	if err != nil {
		t.Fatalf("parseSortParts returned error: %v", err)
	}
	if len(parts) != 2 || parts[0].field != "release_date" || parts[0].dir != "DESC" || parts[1].field != "content_id" || parts[1].dir != "ASC" {
		t.Fatalf("parts = %+v, want release_date DESC and content_id ASC", parts)
	}
}

func TestDVDLookupNormalizationAndFallback(t *testing.T) {
	tests := []struct {
		raw      string
		lookup   string
		fallback string
	}{
		{raw: "ABC-123", lookup: "abc123", fallback: "abc123"},
		{raw: "abc123", lookup: "abc123", fallback: "abc123"},
		{raw: "ABC_123", lookup: "abc123", fallback: "abc123"},
		{raw: " ABC 123 ", lookup: "abc123", fallback: "abc123"},
		{raw: "300MAAN-778", lookup: "300maan778", fallback: ""},
		{raw: "FC2-PPV-1234567", lookup: "fc2ppv1234567", fallback: ""},
	}

	for _, tt := range tests {
		if got := normalizeDVDIDForLookup(tt.raw); got != tt.lookup {
			t.Fatalf("normalizeDVDIDForLookup(%q) = %q, want %q", tt.raw, got, tt.lookup)
		}
		if got := contentIDFallbackFromDVDID(tt.raw); got != tt.fallback {
			t.Fatalf("contentIDFallbackFromDVDID(%q) = %q, want %q", tt.raw, got, tt.fallback)
		}
	}
}

func TestVideoCursorRoundTrip(t *testing.T) {
	releaseDate := "2026-05-12"
	encoded := encodeVideoCursor(Video{ContentID: "abc123", ReleaseDate: &releaseDate})
	if encoded == "" {
		t.Fatal("encodeVideoCursor returned empty cursor")
	}

	decoded, err := decodeVideoCursor(encoded)
	if err != nil {
		t.Fatalf("decodeVideoCursor returned error: %v", err)
	}
	if decoded.ContentID != "abc123" || decoded.ReleaseDate == nil || *decoded.ReleaseDate != releaseDate {
		t.Fatalf("decoded cursor = %+v, want content_id abc123 and release date %s", decoded, releaseDate)
	}
	if _, err := decodeVideoCursor("not-base64"); err == nil {
		t.Fatal("decodeVideoCursor accepted invalid cursor")
	}
}

func TestAppendVideoCursorFilterHandlesDuplicateDatesAndNullDates(t *testing.T) {
	releaseDate := "2026-05-12"
	whereClause := "WHERE 1=1"
	args := []interface{}{}
	next := appendVideoCursorFilter(&whereClause, &args, 1, videoCursor{ReleaseDate: &releaseDate, ContentID: "abc123"})
	if next != 3 {
		t.Fatalf("next arg index = %d, want 3", next)
	}
	for _, want := range []string{"release_date < $1::date", "release_date = $1::date AND content_id < $2", "release_date IS NULL"} {
		if !strings.Contains(whereClause, want) {
			t.Fatalf("cursor filter missing %q in %s", want, whereClause)
		}
	}
	if len(args) != 2 || args[0] != releaseDate || args[1] != "abc123" {
		t.Fatalf("args = %#v, want release date and content id", args)
	}

	whereClause = "WHERE 1=1"
	args = nil
	next = appendVideoCursorFilter(&whereClause, &args, 4, videoCursor{ContentID: "null-date"})
	if next != 5 || !strings.Contains(whereClause, "release_date IS NULL AND content_id < $4") {
		t.Fatalf("null-date cursor filter = %s next = %d", whereClause, next)
	}
}

func TestSearchVideosRejectsInvalidParamsBeforeDB(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/search", searchVideos)

	tests := []string{
		"/search?page=0",
		"/search?page_size=nope",
		"/search?year=20x6",
		"/search?release_date_from=2026-99-99",
		"/search?sort_by=unknown:desc",
		"/search?include_total=maybe",
		"/search?random=1&sort_by=release_date:desc",
	}

	for _, path := range tests {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d body = %s, want 400", path, w.Code, w.Body.String())
		}
	}
}

func TestRandomSearchSQLUsesIndexedRandomKey(t *testing.T) {
	sql, args := randomSearchSQL(
		"WHERE 1=1 AND service_code = $1",
		[]interface{}{"digital"},
		2,
		21,
		20,
		0.42,
	)

	if strings.Contains(sql, "ORDER BY RANDOM()") {
		t.Fatalf("random search SQL should not use ORDER BY RANDOM(): %s", sql)
	}
	for _, want := range []string{
		"WITH forward AS",
		"0 AS random_branch",
		"random_key >= $2",
		"UNION ALL",
		"1 AS random_branch",
		"random_key < $2",
		"ORDER BY random_branch ASC, random_key ASC, content_id ASC",
		"LIMIT $4 OFFSET $5",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("random search SQL missing %q: %s", want, sql)
		}
	}
	if len(args) != 5 || args[0] != "digital" || args[1] != 0.42 || args[2] != 41 || args[3] != 21 || args[4] != 20 {
		t.Fatalf("random search args = %#v, want filter args plus seed, branch limit, limit, offset", args)
	}
}

func TestRandomSearchDoesNotForceTotalCount(t *testing.T) {
	if shouldCountSearchTotal(false, true) {
		t.Fatal("random search with include_total=0 should skip COUNT(*)")
	}
	if !shouldCountSearchTotal(true, true) {
		t.Fatal("random search with include_total=1 should still count totals")
	}
	if !shouldCountSearchTotal(true, false) {
		t.Fatal("non-random search with include_total=1 should count totals")
	}
}

func TestActressVideosCanSkipTotalCount(t *testing.T) {
	if shouldCountActressVideosTotal(false) {
		t.Fatal("actress videos with include_total=0 should skip COUNT(*)")
	}
	if !shouldCountActressVideosTotal(true) {
		t.Fatal("actress videos with include_total=1 should count totals")
	}
	if sql := actressVideosCountSQL("WHERE va.actress_id = $1", false); strings.Contains(sql, "COUNT(*)") {
		t.Fatalf("actress videos count SQL should be empty when include_total=0, got %q", sql)
	}
	if sql := actressVideosCountSQL("WHERE va.actress_id = $1", true); !strings.Contains(sql, "SELECT COUNT(*) FROM derived_video_actress") {
		t.Fatalf("actress videos count SQL should count when include_total=1, got %q", sql)
	}
}

func TestResolvedActressVideosCanSkipTotalCount(t *testing.T) {
	if shouldCountResolvedActressVideosTotal(false) {
		t.Fatal("resolved actress videos with include_total=0 should skip COUNT(*)")
	}
	if !shouldCountResolvedActressVideosTotal(true) {
		t.Fatal("resolved actress videos with include_total=1 should count totals")
	}
	if sql := resolvedActressVideosCountSQL("WHERE rva.local_actress_id = $1", false); strings.Contains(sql, "COUNT(") {
		t.Fatalf("resolved actress videos count SQL should be empty when include_total=0, got %q", sql)
	}
	if sql := resolvedActressVideosCountSQL("WHERE rva.local_actress_id = $1", true); !strings.Contains(sql, "COUNT(DISTINCT rv.resolved_id)") {
		t.Fatalf("resolved actress videos count SQL should count when include_total=1, got %q", sql)
	}
}

func TestCatalogSQLIncludesBaseAndOnlyUnmatchedSupplementMovies(t *testing.T) {
	sql := catalogVideoSourceSQL()
	for _, want := range []string{
		"FROM derived_video v",
		"v.service_code <> 'ebook'",
		"FROM supplement_movies sm",
		"sm.matched_content_id IS NULL",
		"COALESCE(sm.status, '') <> 'manual_ignored'",
		"COALESCE(sm.match_status, '') <> 'manual_ignored'",
		"'supp:' || sm.id::text",
		"UNION ALL",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("catalog source SQL missing %q: %s", want, sql)
		}
	}
}

func TestCatalogCountCanSkipTotal(t *testing.T) {
	if sql := catalogVideosCountSQL("", false); sql != "" {
		t.Fatalf("catalog count SQL should be empty when include_total=0, got %q", sql)
	}
	sql := catalogVideosCountSQL("WHERE 1=1", true)
	if !strings.Contains(sql, "SELECT COUNT(*)") || !strings.Contains(sql, "catalog_videos") {
		t.Fatalf("catalog count SQL should count the unified catalog, got %q", sql)
	}
}

func TestCatalogDetailSQLIncludesFullBaseMetadata(t *testing.T) {
	sql := catalogVideoDetailSQL()
	for _, want := range []string{
		"v.comment_en",
		"v.comment_ja",
		"v.maker_id",
		"v.label_id",
		"v.series_id",
		"v.gallery_thumb_first",
		"v.gallery_thumb_last",
		"v.site_id",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("catalog detail SQL missing %q: %s", want, sql)
		}
	}
}

func TestCatalogOrderClauseSupportsEmbySortFields(t *testing.T) {
	sql, err := catalogOrderClause("title:asc,score:desc,runtime_mins:asc", "")
	if err != nil {
		t.Fatalf("catalogOrderClause returned error: %v", err)
	}
	for _, want := range []string{
		"COALESCE(NULLIF(title_ja, ''), NULLIF(title_en, ''), NULLIF(dvd_id, ''), content_id) ASC NULLS LAST",
		"score DESC NULLS LAST",
		"runtime_mins ASC NULLS LAST",
		"content_id ASC",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("catalog order SQL missing %q: %s", want, sql)
		}
	}
}

func TestCatalogOrderClauseSupportsStableRandomSeed(t *testing.T) {
	first, err := catalogOrderClause("random:asc", "session-seed")
	if err != nil {
		t.Fatalf("catalogOrderClause returned error: %v", err)
	}
	second, err := catalogOrderClause("random:asc", "session-seed")
	if err != nil {
		t.Fatalf("catalogOrderClause returned error: %v", err)
	}
	other, err := catalogOrderClause("random:asc", "other-seed")
	if err != nil {
		t.Fatalf("catalogOrderClause returned error: %v", err)
	}
	if first != second {
		t.Fatalf("same random seed produced different SQL: %q != %q", first, second)
	}
	if first == other {
		t.Fatalf("different random seeds produced identical SQL: %q", first)
	}
	if !strings.Contains(first, "md5(content_id ||") {
		t.Fatalf("random order SQL should hash content_id: %s", first)
	}
}

func TestCatalogOrderClauseRejectsUnknownField(t *testing.T) {
	if _, err := catalogOrderClause("unsupported:asc", ""); err == nil {
		t.Fatal("catalogOrderClause accepted an unsupported field")
	}
}

func TestSimpleEntityListsCanSkipTotalCount(t *testing.T) {
	if shouldCountEntityTotal(false) {
		t.Fatal("simple entity lists with include_total=0 should skip COUNT(*)")
	}
	if !shouldCountEntityTotal(true) {
		t.Fatal("simple entity lists with include_total=1 should count totals")
	}
}

func TestListActressesSQLUsesMaterializedMovieCounts(t *testing.T) {
	sql := listActressesSelectSQL("WHERE 1=1", "", "", 1)
	if strings.Contains(sql, "SELECT COUNT(*) FROM derived_video_actress") {
		t.Fatalf("actress list SQL should not use per-row movie count subqueries: %s", sql)
	}
	for _, want := range []string{
		"FROM derived_actress_video_counts avc",
		"JOIN derived_actress a ON a.id = avc.actress_id",
		"avc.movie_count",
		"ORDER BY avc.movie_count DESC, avc.sort_name ASC, avc.actress_id ASC",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("actress list SQL missing %q: %s", want, sql)
		}
	}
}

func TestFilteredListActressesSQLDoesNotDropMissingCountRows(t *testing.T) {
	sql := listActressesSelectSQL("WHERE 1=1 AND a.name_romaji ILIKE $1", "", "", 2)
	for _, want := range []string{
		"FROM derived_actress a",
		"LEFT JOIN derived_actress_video_counts avc ON avc.actress_id = a.id",
		"COALESCE(avc.movie_count, 0)",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("filtered actress list SQL missing %q: %s", want, sql)
		}
	}
}

func TestGetActressSQLIncludesMaterializedMovieCount(t *testing.T) {
	sql := getActressSelectSQL()
	if strings.Contains(sql, "SELECT COUNT(*) FROM derived_video_actress") {
		t.Fatalf("actress detail SQL should not use count subquery: %s", sql)
	}
	for _, want := range []string{
		"LEFT JOIN derived_actress_video_counts avc ON avc.actress_id = a.id",
		"COALESCE(avc.movie_count, 0)",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("actress detail SQL missing %q: %s", want, sql)
		}
	}
}

func TestQueryBudgetWarnings(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/warn", func(c *gin.Context) {
		page, pageSize, ok := parsePaginationParams(c, 20, 100)
		if !ok {
			return
		}
		warnDeepPagination(c, page, pageSize, c.Query("cursor") != "")
		warnSearchQueryBudget(c, c.Query("q"))
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/warn?page=300&page_size=20&q=a", nil))
	if got := w.Header().Get(queryWarningHeader); !strings.Contains(got, "deep_pagination_use_cursor") || !strings.Contains(got, "short_text_search") {
		t.Fatalf("query warning header = %q, want deep pagination and short search warnings", got)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/warn?page=300&page_size=20&cursor=abc&q=ab", nil))
	if got := w.Header().Get(queryWarningHeader); got != "" {
		t.Fatalf("query warning header = %q, want empty when cursor and q length are acceptable", got)
	}
}

func TestNextCursorCanBeGeneratedForFirstPage(t *testing.T) {
	releaseDate := "2026-05-12"
	videos := []Video{
		{ContentID: "newer", ReleaseDate: &releaseDate},
		{ContentID: "older", ReleaseDate: &releaseDate},
	}
	nextCursor := ""
	pageSize := 1
	if len(videos) > pageSize {
		nextCursor = encodeVideoCursor(videos[pageSize-1])
		videos = videos[:pageSize]
	}
	if nextCursor == "" {
		t.Fatal("first page should produce next cursor when there is an extra row")
	}
	decoded, err := decodeVideoCursor(nextCursor)
	if err != nil {
		t.Fatalf("decode next cursor: %v", err)
	}
	if decoded.ContentID != "newer" {
		t.Fatalf("next cursor content_id = %q, want boundary row newer", decoded.ContentID)
	}
	if len(videos) != 1 {
		t.Fatalf("trimmed videos len = %d, want 1", len(videos))
	}
}
