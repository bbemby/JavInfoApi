package main

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

type APIStatusResponse struct {
	Status            string                    `json:"status"`
	Version           string                    `json:"version"`
	GeneratedAt       time.Time                 `json:"generated_at"`
	DB                APIStatusDB               `json:"db"`
	SupplementWorkers APIStatusSupplementWorker `json:"supplement_workers"`
	Sources           APIStatusSources          `json:"sources"`
}

type APIStatusDB struct {
	Status string           `json:"status"`
	PingMS int64            `json:"ping_ms"`
	Error  string           `json:"error,omitempty"`
	Pool   *APIStatusDBPool `json:"pool,omitempty"`
}

type APIStatusDBPool struct {
	AcquiredConns           int32 `json:"acquired_conns"`
	IdleConns               int32 `json:"idle_conns"`
	TotalConns              int32 `json:"total_conns"`
	MaxConns                int32 `json:"max_conns"`
	ConstructingConns       int32 `json:"constructing_conns"`
	AcquireCount            int64 `json:"acquire_count"`
	AcquireDurationMS       int64 `json:"acquire_duration_ms"`
	CanceledAcquireCount    int64 `json:"canceled_acquire_count"`
	EmptyAcquireCount       int64 `json:"empty_acquire_count"`
	NewConnsCount           int64 `json:"new_conns_count"`
	MaxLifetimeDestroyCount int64 `json:"max_lifetime_destroy_count"`
	MaxIdleDestroyCount     int64 `json:"max_idle_destroy_count"`
}

type APIStatusSupplementWorker struct {
	WorkerCount int `json:"worker_count"`
}

type APIStatusSources struct {
	Total               int            `json:"total"`
	RuntimeStatusCounts map[string]int `json:"runtime_status_counts"`
	BudgetLocalActive   int            `json:"budget_local_active"`
	BudgetLocalLimit    int            `json:"budget_local_limit"`
	GlobalLockEnabled   bool           `json:"global_lock_enabled"`
}

func getAPIStatus(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	status := buildAPIStatus(ctx, pool)
	code := http.StatusOK
	if status.Status == "unhealthy" {
		code = http.StatusServiceUnavailable
	}
	c.JSON(code, status)
}

func buildAPIStatus(ctx context.Context, pool *pgxpool.Pool) APIStatusResponse {
	dbStatus := collectDBStatus(ctx, pool)
	sources := collectSourceStatusSummary()
	overall := "healthy"
	if dbStatus.Status != "healthy" {
		overall = "unhealthy"
	} else if hasDegradedSources(sources.RuntimeStatusCounts) {
		overall = "degraded"
	}

	return APIStatusResponse{
		Status:      overall,
		Version:     buildVersion,
		GeneratedAt: time.Now().UTC(),
		DB:          dbStatus,
		SupplementWorkers: APIStatusSupplementWorker{
			WorkerCount: supplementJobWorkerCount,
		},
		Sources: sources,
	}
}

func collectDBStatus(ctx context.Context, pool *pgxpool.Pool) APIStatusDB {
	if pool == nil {
		return APIStatusDB{
			Status: "unhealthy",
			Error:  "database pool is not initialized",
		}
	}

	start := time.Now()
	err := pool.Ping(ctx)
	pingMS := time.Since(start).Milliseconds()
	status := APIStatusDB{
		Status: "healthy",
		PingMS: pingMS,
		Pool:   collectDBPoolStatus(pool.Stat()),
	}
	if err != nil {
		status.Status = "unhealthy"
		status.Error = err.Error()
	}
	return status
}

func collectDBPoolStatus(stat *pgxpool.Stat) *APIStatusDBPool {
	if stat == nil {
		return nil
	}
	return &APIStatusDBPool{
		AcquiredConns:           stat.AcquiredConns(),
		IdleConns:               stat.IdleConns(),
		TotalConns:              stat.TotalConns(),
		MaxConns:                stat.MaxConns(),
		ConstructingConns:       stat.ConstructingConns(),
		AcquireCount:            stat.AcquireCount(),
		AcquireDurationMS:       stat.AcquireDuration().Milliseconds(),
		CanceledAcquireCount:    stat.CanceledAcquireCount(),
		EmptyAcquireCount:       stat.EmptyAcquireCount(),
		NewConnsCount:           stat.NewConnsCount(),
		MaxLifetimeDestroyCount: stat.MaxLifetimeDestroyCount(),
		MaxIdleDestroyCount:     stat.MaxIdleDestroyCount(),
	}
}

func collectSourceStatusSummary() APIStatusSources {
	registry := DefaultSourceRegistry()
	healthStatuses := supplementSourceHealth.Statuses(registry)
	budgetStatuses := supplementSourceBudget.Statuses(registry)
	summary := APIStatusSources{
		Total:               len(healthStatuses),
		RuntimeStatusCounts: map[string]int{},
	}
	for _, status := range healthStatuses {
		summary.RuntimeStatusCounts[status.RuntimeStatus]++
	}
	for _, status := range budgetStatuses {
		summary.BudgetLocalActive += status.LocalActive
		summary.BudgetLocalLimit += status.LocalLimit
		summary.GlobalLockEnabled = summary.GlobalLockEnabled || status.GlobalLockEnabled
	}
	return summary
}

func hasDegradedSources(counts map[string]int) bool {
	for _, status := range []string{"degraded", "cooling_down", "paused"} {
		if counts[status] > 0 {
			return true
		}
	}
	return false
}
