package main

import (
	"context"
	"testing"
)

func TestGetSupplementActressCoverage(t *testing.T) {
	withTestDB(t, func(ctx context.Context) {
		const actressID = 900521
		cleanup := func() {
			// Separate Exec calls: a parameterized multi-statement string uses the
			// extended protocol, which cannot run multiple statements at once.
			bg := context.Background()
			_, _ = pool.Exec(bg, `DELETE FROM source_filmography_items WHERE local_actress_id = $1`, actressID)
			_, _ = pool.Exec(bg, `DELETE FROM supplement_movie_actresses WHERE local_actress_id = $1`, actressID)
			_, _ = pool.Exec(bg, `DELETE FROM supplement_movies WHERE canonical_number IN ('COVAAA001','COVBBB002','COVCCC003','COVDDD004')`)
		}
		cleanup()
		t.Cleanup(cleanup)

		// Merged catalog: 4 works linked to the actress.
		for _, num := range []string{"COVAAA001", "COVBBB002", "COVCCC003", "COVDDD004"} {
			var movieID int64
			if err := pool.QueryRow(ctx, `
				INSERT INTO supplement_movies (canonical_number, status, match_status)
				VALUES ($1, 'candidate', 'candidate') RETURNING id
			`, num).Scan(&movieID); err != nil {
				t.Fatalf("insert supplement_movie %s: %v", num, err)
			}
			if _, err := pool.Exec(ctx, `
				INSERT INTO supplement_movie_actresses (supplement_movie_id, local_actress_id, source, actress_name)
				VALUES ($1, $2, 'avbase', 'テスト女優')
			`, movieID, actressID); err != nil {
				t.Fatalf("link actress: %v", err)
			}
		}

		// Reported per source: avbase 2 (anchor), javbus 3.
		seed := []struct {
			source, movieID, number string
		}{
			{"avbase", "av1", "COVAAA001"},
			{"avbase", "av2", "COVBBB002"},
			{"javbus", "jb1", "COVAAA001"},
			{"javbus", "jb2", "COVCCC003"},
			{"javbus", "jb3", "COVDDD004"},
		}
		for _, s := range seed {
			if _, err := pool.Exec(ctx, `
				INSERT INTO source_filmography_items (source, local_actress_id, source_actor_id, source_movie_id, normalized_number)
				VALUES ($1, $2, $3, $4, $5)
			`, s.source, actressID, s.source+"-actor", s.movieID, s.number); err != nil {
				t.Fatalf("seed filmography item: %v", err)
			}
		}

		coverage, err := newSupplementRepository(pool).GetSupplementActressCoverage(ctx, actressID)
		if err != nil {
			t.Fatalf("GetSupplementActressCoverage: %v", err)
		}
		if coverage.AnchorSource != "avbase" || coverage.AnchorCount != 2 {
			t.Fatalf("anchor = %s/%d, want avbase/2 (%+v)", coverage.AnchorSource, coverage.AnchorCount, coverage)
		}
		if coverage.UnionReported != 4 {
			t.Fatalf("union_reported = %d, want 4 (%+v)", coverage.UnionReported, coverage)
		}
		if coverage.CatalogCount != 4 {
			t.Fatalf("catalog_count = %d, want 4 (%+v)", coverage.CatalogCount, coverage)
		}
		if coverage.NetNewOverAnchor != 2 {
			t.Fatalf("net_new_over_anchor = %d, want 2 (%+v)", coverage.NetNewOverAnchor, coverage)
		}
		bySource := map[string]int{}
		for _, ps := range coverage.PerSource {
			bySource[ps.Source] = ps.Count
		}
		if bySource["avbase"] != 2 || bySource["javbus"] != 3 {
			t.Fatalf("per_source = %+v, want avbase:2 javbus:3", coverage.PerSource)
		}
	})
}
