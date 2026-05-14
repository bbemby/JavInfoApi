package main

import (
	"context"
	"flag"
	"log"
	"time"
)

func runCLICommand(args []string) bool {
	if len(args) < 2 {
		return false
	}
	switch args[1] {
	case "migrate":
		fs := flag.NewFlagSet("migrate", flag.ExitOnError)
		dir := fs.String("dir", "docs/sql", "directory containing SQL migration files")
		dryRun := fs.Bool("dry-run", false, "load and validate migration files without applying them")
		if err := fs.Parse(args[2:]); err != nil {
			log.Fatalf("Invalid migrate flags: %v", err)
		}
		cfg := loadConfig()
		if err := cfg.Validate(); err != nil {
			log.Fatalf("Invalid configuration: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := runMigrations(ctx, cfg, *dir, *dryRun); err != nil {
			log.Fatalf("Migration failed: %v", err)
		}
		return true
	default:
		return false
	}
}
