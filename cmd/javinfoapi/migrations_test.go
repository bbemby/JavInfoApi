package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationChecksumIsStable(t *testing.T) {
	got := migrationChecksum([]byte("SELECT 1;\n"))
	want := "b4e0497804e46e0a0b0b8c31975b062152d551bac49c3c2e80932567b4085dcd"
	if got != want {
		t.Fatalf("checksum = %s, want %s", got, want)
	}
}

func TestLoadMigrationFilesSortsSQLFiles(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"002_second.sql": "SELECT 2;",
		"001_first.sql":  "SELECT 1;",
		"README.md":      "ignore",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	migrations, err := loadMigrationFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(migrations) != 2 {
		t.Fatalf("migration count = %d, want 2", len(migrations))
	}
	if migrations[0].Name != "001_first.sql" || migrations[1].Name != "002_second.sql" {
		t.Fatalf("migration order = %+v", migrations)
	}
	if migrations[0].Checksum == "" || migrations[1].Checksum == "" {
		t.Fatalf("migration checksums were not populated: %+v", migrations)
	}
}

func TestRunMigrationsDryRunRejectsEmptyMigration(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "001_empty.sql"), []byte("  \n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := runMigrations(context.Background(), Config{}, dir, true)
	if err == nil {
		t.Fatal("dry-run accepted empty migration")
	}
}

func TestRunMigrationsDryRunUsesDocsSQL(t *testing.T) {
	if err := runMigrations(context.Background(), Config{}, "../../docs/sql", true); err != nil {
		t.Fatalf("docs/sql migration dry-run failed: %v", err)
	}
}

func TestDocsSQLIncludesActressAvatarOverridesMigration(t *testing.T) {
	migrations, err := loadMigrationFiles("../../docs/sql")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, migration := range migrations {
		if migration.Name == "003_actress_avatar_overrides.sql" {
			found = true
			if !strings.Contains(migration.SQL, "CREATE TABLE IF NOT EXISTS actress_avatar_overrides") {
				t.Fatalf("migration SQL missing actress_avatar_overrides table: %s", migration.SQL)
			}
		}
	}
	if !found {
		t.Fatal("003_actress_avatar_overrides.sql was not loaded")
	}
}

func TestDocsSQLIncludesActressAvatarHealthMigration(t *testing.T) {
	migrations, err := loadMigrationFiles("../../docs/sql")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, migration := range migrations {
		if migration.Name == "004_actress_avatar_health.sql" {
			found = true
			if !strings.Contains(migration.SQL, "CREATE TABLE IF NOT EXISTS actress_avatar_health") {
				t.Fatalf("migration SQL missing actress_avatar_health table: %s", migration.SQL)
			}
			if !strings.Contains(migration.SQL, "status TEXT NOT NULL") {
				t.Fatalf("migration SQL missing health status column: %s", migration.SQL)
			}
		}
	}
	if !found {
		t.Fatal("004_actress_avatar_health.sql was not loaded")
	}
}

func TestDocsSQLIncludesPGTrgmExtensionMigration(t *testing.T) {
	migrations, err := loadMigrationFiles("../../docs/sql")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, migration := range migrations {
		if migration.Name == "005_pg_trgm_extension.sql" {
			found = true
			if !strings.Contains(migration.SQL, "CREATE EXTENSION IF NOT EXISTS pg_trgm") {
				t.Fatalf("migration SQL missing pg_trgm extension creation: %s", migration.SQL)
			}
		}
	}
	if !found {
		t.Fatal("005_pg_trgm_extension.sql was not loaded")
	}
}

func TestDocsSQLIncludesAnalyzeAfterIndexesMigration(t *testing.T) {
	migrations, err := loadMigrationFiles("../../docs/sql")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, migration := range migrations {
		if migration.Name == "006_analyze_after_indexes.sql" {
			found = true
			if !strings.Contains(migration.SQL, "ANALYZE derived_video") {
				t.Fatalf("migration SQL missing derived_video analyze: %s", migration.SQL)
			}
			if !strings.Contains(migration.SQL, "ANALYZE derived_maker") {
				t.Fatalf("migration SQL missing derived_maker analyze: %s", migration.SQL)
			}
		}
	}
	if !found {
		t.Fatal("006_analyze_after_indexes.sql was not loaded")
	}
}

func TestDocsSQLIncludesRandomKeyMigration(t *testing.T) {
	migrations, err := loadMigrationFiles("../../docs/sql")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, migration := range migrations {
		if migration.Name == "007_random_key_index.sql" {
			found = true
			for _, want := range []string{
				"ADD COLUMN IF NOT EXISTS random_key",
				"GENERATED ALWAYS AS",
				"idx_derived_video_random_key_content",
				"ANALYZE derived_video",
			} {
				if !strings.Contains(migration.SQL, want) {
					t.Fatalf("migration SQL missing %q: %s", want, migration.SQL)
				}
			}
		}
	}
	if !found {
		t.Fatal("007_random_key_index.sql was not loaded")
	}
}

func TestDocsSQLIncludesActressVideoCountsMigration(t *testing.T) {
	migrations, err := loadMigrationFiles("../../docs/sql")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, migration := range migrations {
		if migration.Name == "008_actress_video_counts.sql" {
			found = true
			for _, want := range []string{
				"CREATE TABLE IF NOT EXISTS derived_actress_video_counts",
				"refresh_derived_actress_video_counts",
				"idx_derived_actress_video_counts_rank",
				"ANALYZE derived_actress_video_counts",
			} {
				if !strings.Contains(migration.SQL, want) {
					t.Fatalf("migration SQL missing %q: %s", want, migration.SQL)
				}
			}
		}
	}
	if !found {
		t.Fatal("008_actress_video_counts.sql was not loaded")
	}
}

func TestDocsSQLIncludesDVDIDTrigramIndexMigration(t *testing.T) {
	migrations, err := loadMigrationFiles("../../docs/sql")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, migration := range migrations {
		if migration.Name == "009_dvd_id_trgm_index.sql" {
			found = true
			for _, want := range []string{
				"idx_derived_video_dvd_id_trgm",
				"dvd_id gin_trgm_ops",
				"ANALYZE derived_video",
			} {
				if !strings.Contains(migration.SQL, want) {
					t.Fatalf("migration SQL missing %q: %s", want, migration.SQL)
				}
			}
		}
	}
	if !found {
		t.Fatal("009_dvd_id_trgm_index.sql was not loaded")
	}
}

func TestDocsSQLIncludesSupplementMatchFunctionalIndexes(t *testing.T) {
	migrations, err := loadMigrationFiles("../../docs/sql")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, migration := range migrations {
		if migration.Name == "012_supplement_match_functional_indexes.sql" {
			found = true
			for _, want := range []string{
				"idx_derived_video_dvd_norm",
				"idx_derived_video_content_id_upper",
				// Must match the exact expressions in findR18MatchCandidates,
				// else the planner ignores the index and seq-scans derived_video.
				"regexp_replace(upper(COALESCE(dvd_id, '')), '[-_[:space:]]', '', 'g')",
				"upper(content_id)",
				"ANALYZE derived_video",
			} {
				if !strings.Contains(migration.SQL, want) {
					t.Fatalf("migration SQL missing %q: %s", want, migration.SQL)
				}
			}
		}
	}
	if !found {
		t.Fatal("012_supplement_match_functional_indexes.sql was not loaded")
	}
}

func TestPrintMigrationDryRunIncludesChecksums(t *testing.T) {
	var out bytes.Buffer
	files := []migrationFile{{Name: "001_first.sql", Checksum: "abc123"}}
	printMigrationDryRun(&out, files)
	got := out.String()
	if !strings.Contains(got, "001_first.sql") || !strings.Contains(got, "checksum=abc123") {
		t.Fatalf("dry-run output = %q, want migration name and checksum", got)
	}
}
