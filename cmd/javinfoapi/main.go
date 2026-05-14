package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var pool *pgxpool.Pool

func main() {
	if handled := runCLICommand(os.Args); handled {
		return
	}
	cfg := loadConfig()
	if err := cfg.Validate(); err != nil {
		log.Fatalf("Invalid configuration: %v", err)
	}

	app, err := newApplication(context.Background(), cfg)
	if err != nil {
		log.Fatalf("Failed to initialize application: %v", err)
	}
	defer app.Close()

	go func() {
		if err := app.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("Shutting down server...")

	httpShutdownCtx, cancelHTTPShutdown := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelHTTPShutdown()

	if err := app.Shutdown(httpShutdownCtx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}
	workerShutdownCtx, cancelWorkerShutdown := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelWorkerShutdown()
	if !app.WaitForSupplementWorkers(workerShutdownCtx) {
		log.Println("Supplement workers did not finish before shutdown timeout")
	}

	log.Println("Server exited")
}
