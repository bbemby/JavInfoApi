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
		"/search?random=1",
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

func TestRandomWindowOffsetBounds(t *testing.T) {
	tests := []struct {
		name       string
		totalCount int
		queryLimit int
		wantMin    int
		wantMax    int
	}{
		{name: "empty result", totalCount: 0, queryLimit: 21, wantMin: 0, wantMax: 0},
		{name: "short result", totalCount: 12, queryLimit: 21, wantMin: 0, wantMax: 0},
		{name: "exact window", totalCount: 21, queryLimit: 21, wantMin: 0, wantMax: 0},
		{name: "large result", totalCount: 6000, queryLimit: 21, wantMin: 0, wantMax: 5979},
		{name: "bad limit", totalCount: 6000, queryLimit: 0, wantMin: 0, wantMax: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := randomWindowOffset(tt.totalCount, tt.queryLimit)
			if got < tt.wantMin || got > tt.wantMax {
				t.Fatalf("randomWindowOffset(%d, %d) = %d, want within [%d, %d]", tt.totalCount, tt.queryLimit, got, tt.wantMin, tt.wantMax)
			}
		})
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
