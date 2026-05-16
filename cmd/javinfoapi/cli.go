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
	if !isKnownCLICommand(args[1]) {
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
	case "sync-gfriends-avatars":
		fs := flag.NewFlagSet("sync-gfriends-avatars", flag.ExitOnError)
		apply := fs.Bool("apply", false, "write planned avatar overrides to the database")
		includeRomajiUnique := fs.Bool("include-romaji-unique", false, "allow unique name_romaji matches")
		filePath := fs.String("file", "", "local gfriends Filetree.json path")
		filetreeURL := fs.String("url", "", "gfriends Filetree.json URL")
		if err := fs.Parse(args[2:]); err != nil {
			log.Fatalf("Invalid sync-gfriends-avatars flags: %v", err)
		}
		cfg := loadConfig()
		if err := cfg.Validate(); err != nil {
			log.Fatalf("Invalid configuration: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		if err := runGfriendsAvatarSync(ctx, cfg, gfriendsSyncOptions{
			Apply:               *apply,
			IncludeRomajiUnique: *includeRomajiUnique,
			FilePath:            *filePath,
			FiletreeURL:         *filetreeURL,
		}); err != nil {
			log.Fatalf("Gfriends avatar sync failed: %v", err)
		}
		return true
	default:
		return false
	}
}

func isKnownCLICommand(command string) bool {
	switch command {
	case "migrate", "sync-gfriends-avatars":
		return true
	default:
		return false
	}
}
