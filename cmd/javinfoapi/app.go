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
	workerCtx, stopSupplementWorkers := context.WithCancel(context.Background())
	a.stopSupplementWorkers = stopSupplementWorkers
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
