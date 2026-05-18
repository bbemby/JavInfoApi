package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResolveActressAvatarCheckURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "absolute", raw: "https://cdn.example/avatar.jpg?t=1", want: "https://cdn.example/avatar.jpg?t=1"},
		{name: "dmm filename", raw: "sinoda_ayumi.jpg", want: "https://awsimgsrc.dmm.co.jp/pics_dig/mono/actjpgs/sinoda_ayumi.jpg"},
		{name: "pics dig path", raw: "pics_dig/mono/actjpgs/julia.jpg", want: "https://awsimgsrc.dmm.co.jp/pics_dig/mono/actjpgs/julia.jpg"},
		{name: "mono act path", raw: "mono/actjpgs/iioka_kanako.jpg", want: "https://awsimgsrc.dmm.co.jp/pics_dig/mono/actjpgs/iioka_kanako.jpg"},
		{name: "blank", raw: "  ", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveActressAvatarCheckURL(tt.raw); got != tt.want {
				t.Fatalf("resolveActressAvatarCheckURL(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestRunActressAvatarHealthVerificationDryRunDoesNotWrite(t *testing.T) {
	server := newAvatarHealthTestServer(t)
	defer server.Close()

	withTestDB(t, func(ctx context.Context) {
		seedAvatarHealthVerificationActresses(t, ctx, server.URL)

		var out bytes.Buffer
		err := runActressAvatarHealthVerification(ctx, loadConfig(), actressAvatarHealthOptions{
			Limit:       1,
			Concurrency: 1,
			Output:      &out,
			HTTPClient:  server.Client(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "dry-run: no database changes were written") {
			t.Fatalf("output = %q, want dry-run message", out.String())
		}

		var count int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM actress_avatar_health WHERE actress_id IN (-900021, -900022)`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("health rows after dry-run = %d, want 0", count)
		}
	})
}

func TestRunActressAvatarHealthVerificationApplyWritesHealthRows(t *testing.T) {
	server := newAvatarHealthTestServer(t)
	defer server.Close()

	withTestDB(t, func(ctx context.Context) {
		seedAvatarHealthVerificationActresses(t, ctx, server.URL)

		var out bytes.Buffer
		err := runActressAvatarHealthVerification(ctx, loadConfig(), actressAvatarHealthOptions{
			Apply:       true,
			Limit:       2,
			Concurrency: 1,
			Output:      &out,
			HTTPClient:  server.Client(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "written=2") {
			t.Fatalf("output = %q, want two written rows", out.String())
		}

		rows, err := pool.Query(ctx, `
			SELECT actress_id, status
			FROM actress_avatar_health
			WHERE actress_id IN (-900021, -900022)
			ORDER BY actress_id
		`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		got := map[int]string{}
		for rows.Next() {
			var id int
			var status string
			if err := rows.Scan(&id, &status); err != nil {
				t.Fatal(err)
			}
			got[id] = status
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		want := map[int]string{-900022: actressAvatarHealthInvalid, -900021: actressAvatarHealthValid}
		gotJSON, _ := json.Marshal(got)
		wantJSON, _ := json.Marshal(want)
		if string(gotJSON) != string(wantJSON) {
			t.Fatalf("health rows = %s, want %s", gotJSON, wantJSON)
		}
	})
}

func newAvatarHealthTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/valid.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Content-Length", "3")
			if r.Method != http.MethodHead {
				_, _ = w.Write([]byte{1, 2, 3})
			}
		case "/missing.jpg":
			http.NotFound(w, r)
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
}

func seedAvatarHealthVerificationActresses(t *testing.T, ctx context.Context, serverURL string) {
	t.Helper()
	ensureActressAvatarHealthTestTable(t, ctx)
	if _, err := pool.Exec(ctx, `
		DELETE FROM actress_avatar_health WHERE actress_id IN (-900021, -900022);
		DELETE FROM derived_video_actress WHERE actress_id IN (-900021, -900022);
		DELETE FROM derived_actress WHERE id IN (-900021, -900022);
	`); err != nil {
		t.Fatalf("seed avatar health verification actresses: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO derived_actress (id, name_romaji, name_kanji, name_kana, image_url)
		VALUES
			(-900022, 'Avatar Health Invalid CLI', '失効花子', 'しっこうはなこ', $2),
			(-900021, 'Avatar Health Valid CLI', '健全花子', 'けんぜんはなこ', $1)
	`, serverURL+"/valid.jpg", serverURL+"/missing.jpg"); err != nil {
		t.Fatalf("insert avatar health verification actresses: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `
			DELETE FROM actress_avatar_health WHERE actress_id IN (-900021, -900022);
			DELETE FROM derived_video_actress WHERE actress_id IN (-900021, -900022);
			DELETE FROM derived_actress WHERE id IN (-900021, -900022);
		`)
	})
}

func TestCheckActressAvatarHealthValidatesImageResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Content-Length", "3")
			if r.Method != http.MethodHead {
				_, _ = w.Write([]byte{1, 2, 3})
			}
		case "/html":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = w.Write([]byte("<html></html>"))
			}
		case "/empty.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Content-Length", "0")
			w.WriteHeader(http.StatusOK)
		case "/not-found.jpg":
			http.NotFound(w, r)
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	valid := checkActressAvatarHealth(context.Background(), server.URL+"/ok.jpg", server.Client())
	if valid.Status != actressAvatarHealthValid || valid.HTTPStatus == nil || *valid.HTTPStatus != http.StatusOK {
		t.Fatalf("valid health = %+v, want status valid and HTTP 200", valid)
	}

	html := checkActressAvatarHealth(context.Background(), server.URL+"/html", server.Client())
	if html.Status != actressAvatarHealthInvalid || !strings.Contains(html.Error, "content-type") {
		t.Fatalf("html health = %+v, want invalid content-type", html)
	}

	empty := checkActressAvatarHealth(context.Background(), server.URL+"/empty.jpg", server.Client())
	if empty.Status != actressAvatarHealthInvalid || !strings.Contains(empty.Error, "empty") {
		t.Fatalf("empty health = %+v, want invalid empty image", empty)
	}

	missing := checkActressAvatarHealth(context.Background(), server.URL+"/not-found.jpg", server.Client())
	if missing.Status != actressAvatarHealthInvalid || missing.HTTPStatus == nil || *missing.HTTPStatus != http.StatusNotFound {
		t.Fatalf("missing health = %+v, want invalid 404", missing)
	}
}
