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
		replaceExisting := fs.Bool("replace-existing", false, "write gfriends overrides even when JavInfo already has an image_url")
		conflictPolicy := fs.String("conflict-policy", gfriendsConflictPolicyInputer, "gfriends conflict policy: inputer or unique")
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
			ReplaceExisting:     *replaceExisting,
			ConflictPolicy:      *conflictPolicy,
			FilePath:            *filePath,
			FiletreeURL:         *filetreeURL,
		}); err != nil {
			log.Fatalf("Gfriends avatar sync failed: %v", err)
		}
		return true
	case "verify-actress-avatars":
		fs := flag.NewFlagSet("verify-actress-avatars", flag.ExitOnError)
		apply := fs.Bool("apply", false, "write avatar health checks to the database")
		recheckAll := fs.Bool("recheck-all", false, "check every actress with an effective image_url")
		limit := fs.Int("limit", 0, "maximum actresses to check; 0 means no limit")
		concurrency := fs.Int("concurrency", 16, "number of concurrent avatar checks")
		if err := fs.Parse(args[2:]); err != nil {
			log.Fatalf("Invalid verify-actress-avatars flags: %v", err)
		}
		cfg := loadConfig()
		if err := cfg.Validate(); err != nil {
			log.Fatalf("Invalid configuration: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		if err := runActressAvatarHealthVerification(ctx, cfg, actressAvatarHealthOptions{
			Apply:       *apply,
			RecheckAll:  *recheckAll,
			Limit:       *limit,
			Concurrency: *concurrency,
		}); err != nil {
			log.Fatalf("Actress avatar verification failed: %v", err)
		}
		return true
	default:
		return false
	}
}

func isKnownCLICommand(command string) bool {
	switch command {
	case "migrate", "sync-gfriends-avatars", "verify-actress-avatars":
		return true
	default:
		return false
	}
}
