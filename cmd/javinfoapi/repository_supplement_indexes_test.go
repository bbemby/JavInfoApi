package main

import (
	"context"
	"testing"
)

func TestEnsureCatalogMatchIndexes(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		repo := newSupplementRepository(pool)
		// Idempotent: this runs on every boot, so repeated calls must be safe.
		for i := 1; i <= 2; i++ {
			if err := repo.EnsureCatalogMatchIndexes(ctx); err != nil {
				t.Fatalf("EnsureCatalogMatchIndexes call %d: %v", i, err)
			}
		}

		var catalog *string
		if err := pool.QueryRow(ctx, `SELECT to_regclass('derived_video')::text`).Scan(&catalog); err != nil {
			t.Fatal(err)
		}
		if catalog == nil {
			t.Skip("derived_video absent in test DB; ensure is a no-op by design")
		}
		for _, idx := range []string{"idx_derived_video_dvd_norm", "idx_derived_video_content_id_upper"} {
			var n int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_indexes WHERE indexname = $1`, idx).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 1 {
				t.Fatalf("index %s missing after ensure (count=%d)", idx, n)
			}
		}
	})
}
