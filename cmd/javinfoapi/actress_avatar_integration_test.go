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

func TestGetActressPrefersOriginalImageAndIgnoresDisabledOverride(t *testing.T) {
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
		if actress.ImageURL == nil || *actress.ImageURL != "original.jpg" {
			t.Fatalf("image_url = %v, want original image", actress.ImageURL)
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
