package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

type migrationFile struct {
	Name     string
	SQL      string
	Checksum string
}

func loadMigrationFiles(dir string) ([]migrationFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	files := make([]migrationFile, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		files = append(files, migrationFile{Name: entry.Name(), SQL: string(body), Checksum: migrationChecksum(body)})
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].Name < files[j].Name
	})
	return files, nil
}

func migrationChecksum(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func runMigrations(ctx context.Context, cfg Config, dir string, dryRun bool) error {
	files, err := loadMigrationFiles(dir)
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	if len(files) == 0 {
		return fmt.Errorf("no migration files found in %s", dir)
	}
	for _, file := range files {
		if strings.TrimSpace(file.SQL) == "" {
			return fmt.Errorf("migration %s is empty", file.Name)
		}
	}
	if dryRun {
		printMigrationDryRun(os.Stdout, files)
		return nil
	}

	pool, err := initDB(cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := ensureSchemaMigrations(ctx, pool); err != nil {
		return err
	}
	applied, err := loadAppliedMigrations(ctx, pool)
	if err != nil {
		return err
	}
	for _, file := range files {
		if checksum, ok := applied[file.Name]; ok {
			if checksum != file.Checksum {
				return fmt.Errorf("migration %s checksum mismatch: database=%s file=%s", file.Name, checksum, file.Checksum)
			}
			fmt.Printf("skipping applied migration: %s\n", file.Name)
			continue
		}
		fmt.Printf("applying migration: %s\n", file.Name)
		if err := applyMigration(ctx, pool, file); err != nil {
			return fmt.Errorf("apply migration %s: %w", file.Name, err)
		}
	}
	return nil
}

func printMigrationDryRun(w io.Writer, files []migrationFile) {
	for _, file := range files {
		fmt.Fprintf(w, "migration dry-run ok: %s checksum=%s\n", file.Name, file.Checksum)
	}
}

func ensureSchemaMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			filename TEXT PRIMARY KEY,
			checksum TEXT NOT NULL,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("ensure schema_migrations: %w", err)
	}
	return nil
}

func loadAppliedMigrations(ctx context.Context, pool *pgxpool.Pool) (map[string]string, error) {
	rows, err := pool.Query(ctx, `SELECT filename, checksum FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("load applied migrations: %w", err)
	}
	defer rows.Close()

	applied := map[string]string{}
	for rows.Next() {
		var filename, checksum string
		if err := rows.Scan(&filename, &checksum); err != nil {
			return nil, err
		}
		applied[filename] = checksum
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return applied, nil
}

func applyMigration(ctx context.Context, pool *pgxpool.Pool, file migrationFile) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, file.SQL); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO schema_migrations (filename, checksum)
		VALUES ($1, $2)
	`, file.Name, file.Checksum); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
