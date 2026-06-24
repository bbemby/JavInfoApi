package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

const sourceHealthCooldownFailures = 3

var sourceHealthCooldownDuration = 10 * time.Minute

type SupplementSourceHealth struct {
	Source              string     `json:"source"`
	DisplayName         string     `json:"display_name"`
	RuntimeStatus       string     `json:"runtime_status"`
	SuccessCount        int        `json:"success_count"`
	FailureCount        int        `json:"failure_count"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	LastSuccessAt       *time.Time `json:"last_success_at,omitempty"`
	LastFailureAt       *time.Time `json:"last_failure_at,omitempty"`
	LastErrorType       string     `json:"last_error_type,omitempty"`
	LastError           string     `json:"last_error,omitempty"`
	CooldownUntil       *time.Time `json:"cooldown_until,omitempty"`
}

type SupplementSourcePauseRequest struct {
	Reason          string `json:"reason,omitempty"`
	DurationMinutes int    `json:"duration_minutes,omitempty"`
}

type SupplementSourceActionResult struct {
	Source string                 `json:"source"`
	Status string                 `json:"status"`
	Health SupplementSourceHealth `json:"health"`
}

type supplementHTTPError struct {
	status int
	msg    string
}

func (e *supplementHTTPError) Error() string { return e.msg }

type sourceHealthRecord struct {
	SuccessCount        int
	FailureCount        int
	ConsecutiveFailures int
	LastSuccessAt       *time.Time
	LastFailureAt       *time.Time
	LastErrorType       string
	LastError           string
	CooldownUntil       *time.Time
}

type SourceHealthManager struct {
	mu      sync.RWMutex
	records map[string]*sourceHealthRecord
	now     func() time.Time
	store   *supplementRepository
}

var supplementSourceHealth = NewSourceHealthManager()

func NewSourceHealthManager() *SourceHealthManager {
	return &SourceHealthManager{
		records: map[string]*sourceHealthRecord{},
		now:     func() time.Time { return time.Now().UTC() },
	}
}

func (m *SourceHealthManager) SetStore(store *supplementRepository) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store = store
}

func (m *SourceHealthManager) Load(ctx context.Context, registry SourceRegistry) error {
	m.mu.RLock()
	store := m.store
	m.mu.RUnlock()
	if store == nil {
		return nil
	}
	statuses, err := store.ListSupplementSourceHealth(ctx)
	if err != nil {
		return err
	}
	known := map[string]struct{}{}
	for source := range registry.sources {
		known[source] = struct{}{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, status := range statuses {
		source := normalizeSourceName(status.Source)
		if _, ok := known[source]; !ok {
			continue
		}
		m.records[source] = &sourceHealthRecord{
			SuccessCount:        status.SuccessCount,
			FailureCount:        status.FailureCount,
			ConsecutiveFailures: status.ConsecutiveFailures,
			LastSuccessAt:       status.LastSuccessAt,
			LastFailureAt:       status.LastFailureAt,
			LastErrorType:       status.LastErrorType,
			LastError:           status.LastError,
			CooldownUntil:       status.CooldownUntil,
		}
	}
	return nil
}

func (m *SourceHealthManager) RecordSuccess(source string) {
	source = normalizeSourceName(source)
	if source == "" || isAllSource(source) {
		return
	}
	m.mu.Lock()
	record := m.recordLocked(source)
	now := m.now()
	record.SuccessCount++
	record.ConsecutiveFailures = 0
	record.LastSuccessAt = &now
	record.CooldownUntil = nil
	status := m.statusLocked(source, DefaultSourceRegistry())
	store := m.store
	m.mu.Unlock()
	persistSupplementSourceHealth(store, status)
}

func (m *SourceHealthManager) RecordFailure(source string, err error) {
	source = normalizeSourceName(source)
	if source == "" || isAllSource(source) || err == nil {
		return
	}
	m.mu.Lock()
	record := m.recordLocked(source)
	now := m.now()
	record.FailureCount++
	record.ConsecutiveFailures++
	record.LastFailureAt = &now
	record.LastErrorType = classifySupplementSourceError(err)
	record.LastError = truncateString(err.Error(), 1000)
	if record.ConsecutiveFailures >= sourceHealthCooldownFailures {
		until := now.Add(sourceHealthCooldownDuration)
		record.CooldownUntil = &until
	}
	status := m.statusLocked(source, DefaultSourceRegistry())
	store := m.store
	m.mu.Unlock()
	persistSupplementSourceHealth(store, status)
}

func (m *SourceHealthManager) IsCoolingDown(source string) bool {
	source = normalizeSourceName(source)
	if source == "" || isAllSource(source) {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	record := m.records[source]
	return record != nil && record.CooldownUntil != nil && record.CooldownUntil.After(m.now())
}

func (m *SourceHealthManager) NextAvailableAt(source string) *time.Time {
	source = normalizeSourceName(source)
	if source == "" || isAllSource(source) {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	record := m.records[source]
	if record == nil || record.CooldownUntil == nil || !record.CooldownUntil.After(m.now()) {
		return nil
	}
	next := *record.CooldownUntil
	return &next
}

func (m *SourceHealthManager) Pause(source, reason string, duration time.Duration, registry SourceRegistry) (SupplementSourceHealth, error) {
	source = normalizeSourceName(source)
	if source == "" || isAllSource(source) {
		return SupplementSourceHealth{}, errors.New("invalid supplement source")
	}
	if _, ok := registry.Get(source); !ok {
		return SupplementSourceHealth{}, errors.New("unsupported supplement source: " + source)
	}
	if duration <= 0 {
		duration = 24 * time.Hour
	}
	m.mu.Lock()
	record := m.recordLocked(source)
	now := m.now()
	until := now.Add(duration)
	record.LastFailureAt = &now
	record.LastErrorType = "manual_pause"
	record.LastError = truncateString(firstNonEmpty(strings.TrimSpace(reason), "manually paused"), 1000)
	record.CooldownUntil = &until
	status := m.statusLocked(source, registry)
	store := m.store
	m.mu.Unlock()
	persistSupplementSourceHealth(store, status)
	return status, nil
}

func (m *SourceHealthManager) Resume(source string, registry SourceRegistry) (SupplementSourceHealth, error) {
	source = normalizeSourceName(source)
	if source == "" || isAllSource(source) {
		return SupplementSourceHealth{}, errors.New("invalid supplement source")
	}
	if _, ok := registry.Get(source); !ok {
		return SupplementSourceHealth{}, errors.New("unsupported supplement source: " + source)
	}
	m.mu.Lock()
	record := m.recordLocked(source)
	record.ConsecutiveFailures = 0
	record.LastErrorType = ""
	record.LastError = ""
	record.CooldownUntil = nil
	status := m.statusLocked(source, registry)
	store := m.store
	m.mu.Unlock()
	persistSupplementSourceHealth(store, status)
	return status, nil
}

func (m *SourceHealthManager) Statuses(registry SourceRegistry) []SupplementSourceHealth {
	sources := allKnownSupplementSources()
	statuses := make([]SupplementSourceHealth, 0, len(sources))
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, source := range sources {
		descriptor, _ := registry.Get(source)
		status := m.statusLockedWithDescriptor(source, descriptor)
		statuses = append(statuses, status)
	}
	return statuses
}

func (m *SourceHealthManager) statusLocked(source string, registry SourceRegistry) SupplementSourceHealth {
	descriptor, _ := registry.Get(source)
	return m.statusLockedWithDescriptor(source, descriptor)
}

func (m *SourceHealthManager) statusLockedWithDescriptor(source string, descriptor SourceDescriptor) SupplementSourceHealth {
	record := m.records[source]
	status := SupplementSourceHealth{
		Source:        source,
		DisplayName:   firstNonEmpty(descriptor.DisplayName, source),
		RuntimeStatus: "unknown",
	}
	if record == nil {
		return status
	}
	status.SuccessCount = record.SuccessCount
	status.FailureCount = record.FailureCount
	status.ConsecutiveFailures = record.ConsecutiveFailures
	status.LastSuccessAt = record.LastSuccessAt
	status.LastFailureAt = record.LastFailureAt
	status.LastErrorType = record.LastErrorType
	status.LastError = record.LastError
	if record.CooldownUntil != nil && record.CooldownUntil.After(m.now()) && record.LastErrorType == "manual_pause" {
		cooldownUntil := *record.CooldownUntil
		status.CooldownUntil = &cooldownUntil
		status.RuntimeStatus = "paused"
	} else if record.CooldownUntil != nil && record.CooldownUntil.After(m.now()) {
		cooldownUntil := *record.CooldownUntil
		status.CooldownUntil = &cooldownUntil
		status.RuntimeStatus = "cooling_down"
	} else if record.ConsecutiveFailures > 0 {
		status.RuntimeStatus = "degraded"
	} else {
		status.RuntimeStatus = "healthy"
	}
	return status
}

func persistSupplementSourceHealth(store *supplementRepository, status SupplementSourceHealth) {
	if store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = store.UpsertSupplementSourceHealth(ctx, status)
}

func (m *SourceHealthManager) recordLocked(source string) *sourceHealthRecord {
	record := m.records[source]
	if record == nil {
		record = &sourceHealthRecord{}
		m.records[source] = record
	}
	return record
}

func classifySupplementSourceError(err error) string {
	if err == nil {
		return ""
	}
	if isSourceBudgetWaitError(err) {
		return "budget_wait"
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	text := strings.ToLower(err.Error())
	switch {
	case strings.Contains(text, "service unavailable"), strings.Contains(text, "bad gateway"), strings.Contains(text, "gateway timeout"), strings.Contains(text, "too many requests"):
		return "http_status"
	case strings.Contains(text, "cloudflare"), strings.Contains(text, "challenge"):
		return "cloudflare"
	case strings.Contains(text, "age verification"), strings.Contains(text, "age check"):
		return "age_verification"
	case strings.Contains(text, "no high-confidence"), strings.Contains(text, "no candidate"), strings.Contains(text, "not found"):
		return "no_candidate"
	case strings.Contains(text, "timeout"), strings.Contains(text, "deadline exceeded"):
		return "timeout"
	case strings.Contains(text, "http status"), strings.Contains(text, "status code"):
		return "http_status"
	case strings.Contains(text, "low quality detail"):
		return "parser_mismatch"
	case strings.Contains(text, "parse"), strings.Contains(text, "selector"):
		return "parser_mismatch"
	case strings.Contains(text, "connection"), strings.Contains(text, "network"), strings.Contains(text, "proxy"):
		return "network"
	default:
		return "unknown"
	}
}

func coolingDownSourceError(source string) error {
	return &supplementHTTPError{
		status: http.StatusTooManyRequests,
		msg:    normalizeSourceName(source) + " source is temporarily unavailable by source health control",
	}
}

func isCoolingDownSourceError(err error) bool {
	var httpErr *supplementHTTPError
	return errors.As(err, &httpErr) && httpErr.status == http.StatusTooManyRequests
}

// isSupplementSourceOutageError reports whether err means the source itself is
// unreachable / won't let us through: network, timeout, Cloudflare challenge,
// 5xx·429, or an age-gate block. ONLY these degrade source health.
//
// Everything else must NOT trip the cooldown circuit breaker — most importantly a
// content miss ("no candidate" / "not found": the site is up and answered, it just
// doesn't carry this particular title or actress), but also a parser quirk or an
// unclassified error. 片库没片子不是来源故障——只有「不能导通」的来源才该被降级/隔离,
// 否则几部冷门片或某站没有的演员就会把健康的来源拖进永久降级。
func isSupplementSourceOutageError(err error) bool {
	switch classifySupplementSourceError(err) {
	case "network", "timeout", "cloudflare", "http_status", "age_verification":
		return true
	default:
		return false
	}
}

func shouldRecordSupplementSourceFailure(err error) bool {
	if err == nil || isCoolingDownSourceError(err) || isSourceBudgetWaitError(err) || isContextCancellationError(err) {
		return false
	}
	return isSupplementSourceOutageError(err)
}

func isRetryableSupplementJobError(err error) bool {
	if isContextCancellationError(err) {
		return false
	}
	var partialErr *partialMovieDetailRetryError
	if errors.As(err, &partialErr) {
		return true
	}
	switch classifySupplementSourceError(err) {
	case "timeout", "network", "http_status", "cloudflare", "budget_wait":
		return true
	default:
		return false
	}
}

func isContextCancellationError(err error) bool {
	return errors.Is(err, context.Canceled)
}

func supplementJobRetryDelay(err error) time.Duration {
	switch classifySupplementSourceError(err) {
	case "budget_wait":
		return 30 * time.Second
	case "cloudflare":
		return 10 * time.Minute
	case "http_status":
		return 3 * time.Minute
	default:
		return 90 * time.Second
	}
}
