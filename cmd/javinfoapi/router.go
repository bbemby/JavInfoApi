package main

import (
	"log"
	"time"

	"github.com/gin-gonic/gin"
)

func newRouter(cfg Config) *gin.Engine {
	r := gin.New()
	r.Use(requestObservabilityMiddleware(time.Duration(cfg.RequestSlowLogMs) * time.Millisecond))
	r.Use(gin.Recovery())
	r.Use(corsMiddleware(cfg.CORSAllowOrigins))

	registerSystemRoutes(r, cfg)
	registerAdminRoutes(r, cfg)
	registerVideoRoutes(r)
	registerMagnetRoutes(r)
	registerActressRoutes(r)
	registerSupplementRoutes(r, cfg)
	registerAuxiliaryRoutes(r)
	return r
}

func registerSystemRoutes(r gin.IRouter, cfg Config) {
	r.GET("/health", healthCheck)
	r.GET("/api/v1/status", getAPIStatus)
	r.GET("/metrics", metricsHandler)
	if cfg.EnablePprof {
		if cfg.SupplementAdminToken == "" {
			log.Println("ENABLE_PPROF=true without SUPPLEMENT_ADMIN_TOKEN; /debug/pprof is unauthenticated")
		}
		registerPprofRoutes(r, cfg.SupplementAdminToken)
	}
	r.PATCH("/api/v1/config", updateRuntimeConfig)
	r.GET("/api/v1/stats", getStats)
}

func registerVideoRoutes(r gin.IRouter) {
	r.GET("/api/v1/videos", listVideos)
	r.GET("/api/v1/videos/search", searchVideos)
	r.GET("/api/v1/videos/:content_id", getVideo)
	r.GET("/api/v1/catalog/videos", listCatalogVideos)
	r.GET("/api/v1/catalog/videos/:catalog_id", getCatalogVideo)
	r.POST("/api/v1/videos/batch", batchGetVideos)
	r.POST("/api/v1/videos/lookup", batchLookupVideos)
}

func registerActressRoutes(r gin.IRouter) {
	r.GET("/api/v1/actresses", listActresses)
	r.GET("/api/v1/actresses/:id", getActress)
	r.GET("/api/v1/actresses/:id/videos", getActressVideos)
	r.POST("/api/v1/actresses/batch_videos", batchActressVideos)
}

func registerSupplementRoutes(r *gin.Engine, cfg Config) {
	supplementRoutes := r.Group("/api/v1/supplement")
	supplementRoutes.Use(supplementAdminMiddleware(cfg.SupplementAdminToken))
	supplementRoutes.POST("/actresses/:id/filmography", supplementActressFilmography)
	supplementRoutes.POST("/actresses/:id/filmography/jobs", createSupplementFilmographyJob)
	supplementRoutes.GET("/actresses/:id/status", getSupplementActressStatus)
	supplementRoutes.GET("/actresses/:id/coverage", getSupplementActressCoverage)
	supplementRoutes.POST("/actresses/:id/resolved/refresh", refreshSupplementActressResolved)
	supplementRoutes.POST("/movies/detail", supplementMovieDetail)
	supplementRoutes.POST("/movies/detail/jobs", createSupplementMovieDetailJob)
	supplementRoutes.POST("/movies/detail/jobs/batch", createSupplementMovieDetailBatchJobs)
	supplementRoutes.POST("/avatars/gfriends/jobs", createGfriendsAvatarSyncJob)
	supplementRoutes.GET("/jobs", listSupplementJobs)
	supplementRoutes.POST("/jobs/recover_stale", recoverStaleSupplementJobs)
	supplementRoutes.GET("/jobs/:id", getSupplementJob)
	supplementRoutes.POST("/jobs/:id/retry", retrySupplementJob)
	supplementRoutes.POST("/jobs/:id/cancel", cancelSupplementJob)
	supplementRoutes.POST("/movies/:id/match", manualMatchSupplementMovie)
	supplementRoutes.POST("/movies/:id/ignore", ignoreSupplementMovie)
	supplementRoutes.POST("/movies/:id/unmatch", unmatchSupplementMovie)
	supplementRoutes.GET("/movies/:id/sources", getSupplementMovieSources)
	supplementRoutes.GET("/movies", listSupplementMovies)
	supplementRoutes.GET("/sources/health", listSupplementSourceHealth)
	supplementRoutes.GET("/sources/budgets", listSupplementSourceBudgets)
	supplementRoutes.GET("/providers/smoke/runs", listSupplementProviderSmokeRuns)
	supplementRoutes.POST("/providers/smoke", runSupplementProviderSmoke)
	supplementRoutes.POST("/sources/:source/pause", pauseSupplementSource)
	supplementRoutes.POST("/sources/:source/resume", resumeSupplementSource)
	supplementRoutes.POST("/sources/:source/check", checkSupplementSource)
	supplementRoutes.GET("/sources", listSupplementSources)
	supplementRoutes.GET("/stats", getSupplementStats)
}

func registerAuxiliaryRoutes(r gin.IRouter) {
	r.GET("/api/v1/makers", listMakers)
	r.GET("/api/v1/labels", listLabels)
	r.GET("/api/v1/series", listSeries)
	r.GET("/api/v1/categories", listCategories)
	r.GET("/api/v1/categories/stats", getCategoryStats)
	r.GET("/api/v1/directors", listDirectors)
	r.GET("/api/v1/actors", listActors)
	r.GET("/api/v1/authors", listAuthors)
}
