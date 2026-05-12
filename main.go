package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

var pool *pgxpool.Pool

func main() {
	cfg := loadConfig()
	apiResponseCache.SetTTL(time.Duration(cfg.CacheTTLSeconds) * time.Second)

	var err error
	pool, err = initDB(cfg)
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer pool.Close()
	supplementRepo := newSupplementRepository(pool)
	if err := supplementRepo.EnsureSupplementRuntimeSchema(context.Background()); err != nil {
		log.Printf("Failed to ensure supplement runtime schema: %v", err)
	}
	supplementSourceBudget.SetPool(pool)
	supplementSourceHealth.SetStore(supplementRepo)
	if err := supplementSourceHealth.Load(context.Background(), DefaultSourceRegistry()); err != nil {
		log.Printf("Failed to load supplement source health: %v", err)
	}
	workerCtx, stopSupplementWorkers := context.WithCancel(context.Background())
	defer stopSupplementWorkers()
	startSupplementJobWorkers(workerCtx, supplementRepo, supplementJobWorkerCount)

	r := gin.New()
	r.Use(requestObservabilityMiddleware(time.Duration(cfg.RequestSlowLogMs) * time.Millisecond))
	r.Use(gin.Recovery())

	// CORS middleware
	r.Use(func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Supplement-Admin-Token, X-Request-ID")
		c.Header("Access-Control-Expose-Headers", "X-Request-ID, X-Query-Warning, X-Cache-Status")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})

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

	// Video endpoints
	r.GET("/api/v1/videos", listVideos)
	r.GET("/api/v1/videos/search", searchVideos)
	r.GET("/api/v1/videos/:content_id", getVideo)
	r.POST("/api/v1/videos/batch", batchGetVideos)
	r.POST("/api/v1/videos/lookup", batchLookupVideos)

	// Actress endpoints
	r.GET("/api/v1/actresses", listActresses)
	r.GET("/api/v1/actresses/:id", getActress)
	r.GET("/api/v1/actresses/:id/videos", getActressVideos)
	r.POST("/api/v1/actresses/batch_videos", batchActressVideos)

	// Supplement endpoints
	supplementRoutes := r.Group("/api/v1/supplement")
	supplementRoutes.Use(supplementAdminMiddleware(cfg.SupplementAdminToken))
	supplementRoutes.POST("/actresses/:id/filmography", supplementActressFilmography)
	supplementRoutes.POST("/actresses/:id/filmography/jobs", createSupplementFilmographyJob)
	supplementRoutes.GET("/actresses/:id/status", getSupplementActressStatus)
	supplementRoutes.POST("/actresses/:id/resolved/refresh", refreshSupplementActressResolved)
	supplementRoutes.POST("/movies/detail", supplementMovieDetail)
	supplementRoutes.POST("/movies/detail/jobs", createSupplementMovieDetailJob)
	supplementRoutes.POST("/movies/detail/jobs/batch", createSupplementMovieDetailBatchJobs)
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
	supplementRoutes.GET("/sources", listSupplementSources)
	supplementRoutes.GET("/stats", getSupplementStats)

	// Auxiliary data endpoints
	r.GET("/api/v1/makers", listMakers)
	r.GET("/api/v1/labels", listLabels)
	r.GET("/api/v1/series", listSeries)
	r.GET("/api/v1/categories", listCategories)
	r.GET("/api/v1/categories/stats", getCategoryStats)
	r.GET("/api/v1/directors", listDirectors)
	r.GET("/api/v1/actors", listActors)
	r.GET("/api/v1/authors", listAuthors)

	// Stats
	r.GET("/api/v1/stats", getStats)

	addr := cfg.ServerHost + ":" + cfg.ServerPort

	// Graceful shutdown
	srv := &http.Server{
		Addr:    addr,
		Handler: r,
	}

	go func() {
		log.Printf("Server starting on %s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("Shutting down server...")
	stopSupplementWorkers()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}

	log.Println("Server exited")
}
