package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestListCategoriesDecensorsNameEn(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		seedDecensorCategoryTestData(t, ctx)
		gin.SetMode(gin.TestMode)
		router := gin.New()
		router.GET("/categories", listCategories)

		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/categories?q=G*******g&cache=0", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", w.Code, w.Body.String())
		}

		var response struct {
			Data []Category `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		var found *Category
		for i := range response.Data {
			if response.Data[i].ID == 990029 {
				found = &response.Data[i]
				break
			}
		}
		if found == nil {
			t.Fatalf("category 990029 missing from categories: %+v", response.Data)
		}
		if found.NameEn != "Gang Bang" {
			t.Fatalf("name_en = %q, want Gang Bang", found.NameEn)
		}
	})
}

func TestListCategoriesUsesDrunkGirlDecensorDefault(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		seedDecensorCategoryTestData(t, ctx)
		gin.SetMode(gin.TestMode)
		router := gin.New()
		router.GET("/categories", listCategories)

		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/categories?q=D***k&cache=0", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", w.Code, w.Body.String())
		}

		var response struct {
			Data []Category `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		var found *Category
		for i := range response.Data {
			if response.Data[i].ID == 990121 {
				found = &response.Data[i]
				break
			}
		}
		if found == nil {
			t.Fatalf("category 990121 missing from categories: %+v", response.Data)
		}
		if found.NameEn != "Drunk Girl" {
			t.Fatalf("name_en = %q, want Drunk Girl", found.NameEn)
		}
	})
}

func TestCategoryStatsDecensorsNameEn(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		seedDecensorCategoryTestData(t, ctx)
		gin.SetMode(gin.TestMode)
		router := gin.New()
		router.GET("/categories/stats", getCategoryStats)

		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/categories/stats?cache=0", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", w.Code, w.Body.String())
		}

		var response []CategoryWithCount
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		var found *CategoryWithCount
		for i := range response {
			if response[i].ID == 990029 {
				found = &response[i]
				break
			}
		}
		if found == nil {
			t.Fatalf("category 990029 missing from stats: %+v", response)
		}
		if found.NameEn != "Gang Bang" {
			t.Fatalf("name_en = %q, want Gang Bang", found.NameEn)
		}
	})
}

func seedDecensorCategoryTestData(t *testing.T, ctx context.Context) {
	t.Helper()
	if _, err := pool.Exec(ctx, `
		DELETE FROM derived_video_category WHERE category_id IN (990029, 990121);
		DELETE FROM derived_category WHERE id IN (990029, 990121);
		INSERT INTO derived_category (id, name_en, name_ja)
		VALUES
			(990029, 'G*******g', NULL),
			(990121, 'D***k Girl', NULL);
	`); err != nil {
		t.Fatalf("seed decensor category data: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `
			DELETE FROM derived_video_category WHERE category_id IN (990029, 990121);
			DELETE FROM derived_category WHERE id IN (990029, 990121);
		`)
	})
}
