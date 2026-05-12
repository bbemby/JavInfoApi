package main

import (
	"context"
	"errors"
	"hash/fnv"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

type SourceBudgetManager struct {
	mu      sync.Mutex
	budgets map[string]chan struct{}
	limit   int
	pool    *pgxpool.Pool
}

var supplementSourceBudget = NewSourceBudgetManager(1)

type sourceBudgetWaitError struct {
	source string
	err    error
}

func (e *sourceBudgetWaitError) Error() string {
	return e.source + " source budget wait failed: " + e.err.Error()
}

func (e *sourceBudgetWaitError) Unwrap() error {
	return e.err
}

func isSourceBudgetWaitError(err error) bool {
	var budgetErr *sourceBudgetWaitError
	return errors.As(err, &budgetErr)
}

func NewSourceBudgetManager(limit int) *SourceBudgetManager {
	if limit < 1 {
		limit = 1
	}
	return &SourceBudgetManager{
		budgets: map[string]chan struct{}{},
		limit:   limit,
	}
}

func (m *SourceBudgetManager) SetPool(pool *pgxpool.Pool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pool = pool
}

func (m *SourceBudgetManager) Statuses(registry SourceRegistry) []SupplementSourceBudgetStatus {
	sources := allKnownSupplementSources()
	statuses := make([]SupplementSourceBudgetStatus, 0, len(sources))
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, source := range sources {
		descriptor, _ := registry.Get(source)
		active := 0
		if budget := m.budgets[source]; budget != nil {
			active = len(budget)
		}
		statuses = append(statuses, SupplementSourceBudgetStatus{
			Source:            source,
			DisplayName:       firstNonEmpty(descriptor.DisplayName, source),
			LocalActive:       active,
			LocalLimit:        m.limit,
			GlobalLockEnabled: m.pool != nil,
		})
	}
	return statuses
}

func (m *SourceBudgetManager) Acquire(ctx context.Context, source string) (func(), error) {
	source = normalizeSourceName(source)
	if source == "" || isAllSource(source) {
		return func() {}, nil
	}
	budget := m.budget(source)
	select {
	case budget <- struct{}{}:
		releaseLocal := func() { <-budget }
		releaseGlobal, err := m.acquireGlobal(ctx, source)
		if err != nil {
			releaseLocal()
			return nil, err
		}
		return func() {
			releaseGlobal()
			releaseLocal()
		}, nil
	case <-ctx.Done():
		return nil, &sourceBudgetWaitError{source: source, err: ctx.Err()}
	}
}

func (m *SourceBudgetManager) acquireGlobal(ctx context.Context, source string) (func(), error) {
	m.mu.Lock()
	pool := m.pool
	m.mu.Unlock()
	if pool == nil {
		return func() {}, nil
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, &sourceBudgetWaitError{source: source, err: err}
	}
	key := sourceBudgetAdvisoryKey(source)
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, key); err != nil {
		conn.Release()
		return nil, &sourceBudgetWaitError{source: source, err: err}
	}
	return func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, key)
		conn.Release()
	}, nil
}

func (m *SourceBudgetManager) budget(source string) chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	budget := m.budgets[source]
	if budget == nil {
		budget = make(chan struct{}, m.limit)
		m.budgets[source] = budget
	}
	return budget
}

func sourceBudgetAdvisoryKey(source string) int64 {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte("javinfoapi:supplement_source_budget:"))
	_, _ = hash.Write([]byte(normalizeSourceName(source)))
	return int64(hash.Sum64())
}
