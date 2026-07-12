package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type application struct {
	cfg                   Config
	pool                  *pgxpool.Pool
	supplementRepo        *supplementRepository
	stopSupplementWorkers context.CancelFunc
	supplementWorkers     *supplementJobWorkerGroup
	server                *http.Server
}

func newApplication(ctx context.Context, cfg Config) (*application, error) {
	configureRuntimeFromConfig(cfg)

	dbPool, err := initDB(cfg)
	if err != nil {
		return nil, err
	}
	pool = dbPool

	app := &application{cfg: cfg, pool: dbPool}
	if err := app.initSupplementRuntime(ctx); err != nil {
		app.Close()
		return nil, err
	}
	app.server = newHTTPServer(cfg, newRouter(cfg))
	return app, nil
}

func configureRuntimeFromConfig(cfg Config) {
	apiResponseCache.SetTTL(time.Duration(cfg.CacheTTLSeconds) * time.Second)
	setSourceProxyURL(cfg.SourceProxyURL)
	setSourceCFSolverURL(cfg.CFSolverURL)
}

func newHTTPServer(cfg Config, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:    cfg.ServerHost + ":" + cfg.ServerPort,
		Handler: handler,
	}
}

func (a *application) initSupplementRuntime(ctx context.Context) error {
	a.supplementRepo = newSupplementRepository(a.pool)
	if err := a.supplementRepo.EnsureSupplementRuntimeSchema(ctx); err != nil {
		log.Printf("Failed to ensure supplement runtime schema: %v", err)
	}
	supplementSourceBudget.SetPool(a.pool)
	supplementSourceHealth.SetStore(a.supplementRepo)
	if err := supplementSourceHealth.Load(ctx, DefaultSourceRegistry()); err != nil {
		log.Printf("Failed to load supplement source health: %v", err)
	}
	// A process crash cannot run the normal shutdown deferral path. Requeue jobs
	// older than the longest worker timeout (the avatar sync allows 30 minutes)
	// plus grace before claiming new work. Marking them failed at 15 minutes
	// both lost durable work and could race a still-healthy avatar sync.
	if recovered, err := a.supplementRepo.RequeueStaleActiveSupplementJobs(ctx, 35*time.Minute); err != nil {
		log.Printf("Failed to recover stale supplement jobs: %v", err)
	} else if recovered > 0 {
		log.Printf("Requeued %d stale supplement jobs during startup", recovered)
	}
	workerCtx, stopSupplementWorkers := context.WithCancel(context.Background())
	a.stopSupplementWorkers = stopSupplementWorkers
	// The 番号-match indexes live on the large, import-replaced derived_video
	// catalog, so ensure them on every boot (survives full imports that skip the
	// migration runner). Background: a fresh import's first build scans ~1.9M
	// rows and must not block startup.
	go func() {
		if err := a.supplementRepo.EnsureCatalogMatchIndexes(workerCtx); err != nil {
			log.Printf("Failed to ensure catalog match indexes: %v", err)
		}
	}()
	a.supplementWorkers = startSupplementJobWorkers(workerCtx, a.supplementRepo, supplementJobWorkerCount)
	// Release the FlareSolverr browser (~1GB) once CF scraping goes idle.
	startCFSolverIdleReaper(workerCtx)
	return nil
}

func (a *application) ListenAndServe() error {
	log.Printf("Server starting on %s", a.server.Addr)
	return a.server.ListenAndServe()
}

func (a *application) Shutdown(ctx context.Context) error {
	if a.stopSupplementWorkers != nil {
		a.stopSupplementWorkers()
	}
	if a.server != nil {
		if err := a.server.Shutdown(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (a *application) WaitForSupplementWorkers(ctx context.Context) bool {
	return a.supplementWorkers.WaitContext(ctx)
}

func (a *application) Close() {
	if a.stopSupplementWorkers != nil {
		a.stopSupplementWorkers()
	}
	if a.pool != nil {
		a.pool.Close()
	}
}
