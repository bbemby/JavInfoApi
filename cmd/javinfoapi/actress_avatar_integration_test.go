package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestGetActressUsesEnabledAvatarOverrideWhenOriginalMissing(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		seedActressAvatarTestData(t, ctx)
		gin.SetMode(gin.TestMode)
		router := gin.New()
		router.GET("/actresses/:id", getActress)

		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/actresses/900001", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", w.Code, w.Body.String())
		}
		var actress Actress
		actress = Actress{}
		if err := json.Unmarshal(w.Body.Bytes(), &actress); err != nil {
			t.Fatal(err)
		}
		if actress.ImageURL == nil || *actress.ImageURL != "https://cdn.example/override.jpg" {
			t.Fatalf("image_url = %v, want enabled override", actress.ImageURL)
		}
	})
}

func TestGetActressUsesEnabledOverrideBeforeOriginalAndIgnoresDisabledOverride(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		seedActressAvatarTestData(t, ctx)
		gin.SetMode(gin.TestMode)
		router := gin.New()
		router.GET("/actresses/:id", getActress)

		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/actresses/900002", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", w.Code, w.Body.String())
		}
		var actress Actress
		if err := json.Unmarshal(w.Body.Bytes(), &actress); err != nil {
			t.Fatal(err)
		}
		if actress.ImageURL == nil || *actress.ImageURL != "https://cdn.example/should-not-win.jpg" {
			t.Fatalf("image_url = %v, want enabled override before original image", actress.ImageURL)
		}

		w = httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/actresses/900003", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", w.Code, w.Body.String())
		}
		actress = Actress{}
		if err := json.Unmarshal(w.Body.Bytes(), &actress); err != nil {
			t.Fatal(err)
		}
		if actress.ImageURL != nil {
			t.Fatalf("image_url = %v, want nil when only disabled override exists", *actress.ImageURL)
		}
	})
}

func TestListActressesCanFilterByValidAvatarHealth(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		seedActressAvatarTestData(t, ctx)
		seedActressAvatarHealthTestData(t, ctx)
		gin.SetMode(gin.TestMode)
		router := gin.New()
		router.GET("/actresses", listActresses)

		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/actresses?q=Health&page=1&page_size=10", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("default status = %d body = %s, want 200", w.Code, w.Body.String())
		}
		var unfiltered PaginatedResponse
		if err := json.Unmarshal(w.Body.Bytes(), &unfiltered); err != nil {
			t.Fatal(err)
		}
		if unfiltered.TotalCount != 3 {
			t.Fatalf("default total_count = %d, want 3", unfiltered.TotalCount)
		}

		w = httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/actresses?q=Health&page=1&page_size=10&has_valid_avatar=1", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("filtered status = %d body = %s, want 200", w.Code, w.Body.String())
		}
		var filtered struct {
			Data       []ActressWithCount `json:"data"`
			TotalCount int                `json:"total_count"`
			TotalPages int                `json:"total_pages"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &filtered); err != nil {
			t.Fatal(err)
		}
		// Keep actresses with an image that is health-valid (900011) or not yet
		// probed (900013); drop the one confirmed invalid (900012).
		if filtered.TotalCount != 2 || filtered.TotalPages != 1 || len(filtered.Data) != 2 {
			t.Fatalf("filtered response = %+v, want two avatar-bearing actresses", filtered)
		}
		gotIDs := map[int]bool{}
		for _, a := range filtered.Data {
			gotIDs[a.ID] = true
		}
		if !gotIDs[900011] || !gotIDs[900013] || gotIDs[900012] {
			t.Fatalf("filtered ids = %v, want {900011, 900013} and not 900012", gotIDs)
		}
	})
}

func withTestDB(t *testing.T, fn func(context.Context)) {
	t.Helper()
	cfg := loadConfig()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dbPool, err := initDB(cfg)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	previousPool := pool
	pool = dbPool
	t.Cleanup(func() {
		pool = previousPool
		dbPool.Close()
	})
	fn(ctx)
}

func seedActressAvatarTestData(t *testing.T, ctx context.Context) {
	t.Helper()
	if _, err := pool.Exec(ctx, `
		DELETE FROM actress_avatar_overrides WHERE actress_id IN (900001, 900002, 900003);
		DELETE FROM derived_actress WHERE id IN (900001, 900002, 900003);
		INSERT INTO derived_actress (id, name_romaji, name_kanji, name_kana, image_url)
		VALUES
			(900001, 'Override Missing', '補完花子', 'ほかんはなこ', ''),
			(900002, 'Original Wins', '原始花子', 'げんしはなこ', 'original.jpg'),
			(900003, 'Disabled Override', '無効花子', 'むこうはなこ', NULL);
		INSERT INTO actress_avatar_overrides (
			actress_id, image_url, source, match_field, match_name,
			gfriends_company, gfriends_alias, gfriends_target, enabled
		)
		VALUES
			(900001, 'https://cdn.example/override.jpg', 'gfriends', 'name_kanji', '補完花子', 'test', '補完花子.jpg', '補完花子.jpg?t=1', TRUE),
			(900002, 'https://cdn.example/should-not-win.jpg', 'gfriends', 'name_kanji', '原始花子', 'test', '原始花子.jpg', '原始花子.jpg?t=1', TRUE),
			(900003, 'https://cdn.example/disabled.jpg', 'gfriends', 'name_kanji', '無効花子', 'test', '無効花子.jpg', '無効花子.jpg?t=1', FALSE);
	`); err != nil {
		t.Fatalf("seed actress avatar test data: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `
			DELETE FROM actress_avatar_overrides WHERE actress_id IN (900001, 900002, 900003);
			DELETE FROM derived_actress WHERE id IN (900001, 900002, 900003);
		`)
	})
}

func seedActressAvatarHealthTestData(t *testing.T, ctx context.Context) {
	t.Helper()
	ensureActressAvatarHealthTestTable(t, ctx)
	if _, err := pool.Exec(ctx, `
		DELETE FROM actress_avatar_health WHERE actress_id IN (900011, 900012, 900013);
		DELETE FROM derived_video_actress WHERE actress_id IN (900011, 900012, 900013);
		DELETE FROM derived_actress WHERE id IN (900011, 900012, 900013);
		INSERT INTO derived_actress (id, name_romaji, name_kanji, name_kana, image_url)
		VALUES
			(900011, 'Health Valid', '有効健康', 'ゆうこうけんこう', 'valid.jpg'),
			(900012, 'Health Invalid', '無効健康', 'むこうけんこう', 'invalid.jpg'),
			(900013, 'Health Missing', '未検健康', 'みけんけんこう', 'missing.jpg');
		INSERT INTO actress_avatar_health (
			actress_id, image_url, check_url, status, http_status, content_type, content_length
		)
		VALUES
			(900011, 'valid.jpg', 'https://cdn.example/valid.jpg', 'valid', 200, 'image/jpeg', 123),
			(900012, 'invalid.jpg', 'https://cdn.example/invalid.jpg', 'invalid', 404, 'text/html', 9);
		-- has_valid_avatar=1 doubles as the discovery filter, which (since
		-- migration 011) also hides actresses with <= 1 movie. Give all three
		-- >1 movie so avatar health is the only differentiator this test exercises.
		INSERT INTO derived_actress_video_counts (actress_id, movie_count)
		VALUES (900011, 2), (900012, 2), (900013, 2);
	`); err != nil {
		t.Fatalf("seed actress avatar health test data: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `
			DELETE FROM actress_avatar_health WHERE actress_id IN (900011, 900012, 900013);
			DELETE FROM derived_video_actress WHERE actress_id IN (900011, 900012, 900013);
			DELETE FROM derived_actress WHERE id IN (900011, 900012, 900013);
		`)
	})
}

func ensureActressAvatarHealthTestTable(t *testing.T, ctx context.Context) {
	t.Helper()
	if _, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS actress_avatar_health (
			actress_id INTEGER PRIMARY KEY REFERENCES derived_actress(id) ON DELETE CASCADE,
			image_url TEXT NOT NULL,
			check_url TEXT NOT NULL,
			status TEXT NOT NULL CHECK (status IN ('valid', 'invalid', 'error')),
			http_status INTEGER,
			content_type TEXT,
			content_length BIGINT,
			error TEXT,
			checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
	`); err != nil {
		t.Fatalf("ensure actress avatar health table: %v", err)
	}
}
