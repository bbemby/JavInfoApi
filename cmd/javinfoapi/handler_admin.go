package main

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const defaultMigrationsDir = "docs/sql"
const adminMigrationTimeout = 30 * time.Minute

var runMigrationsForRequest = runMigrations

type migrationRequest struct {
	DryRun bool `json:"dry_run"`
}

func registerAdminRoutes(r *gin.Engine, cfg Config) {
	adminRoutes := r.Group("/api/v1/admin")
	adminRoutes.Use(supplementAdminMiddleware(cfg.SupplementAdminToken))
	adminRoutes.POST("/migrations", runAdminMigrations(cfg))
}

func runAdminMigrations(cfg Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request migrationRequest
		if !bindOptionalSupplementJSON(c, &request) {
			return
		}

		ctx, cancel := context.WithTimeout(c.Request.Context(), adminMigrationTimeout)
		defer cancel()

		if err := runMigrationsForRequest(ctx, cfg, defaultMigrationsDir, request.DryRun); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "dry_run": request.DryRun})
	}
}
