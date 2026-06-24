package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSourceHealthManagerRecordsCooldownAfterConsecutiveFailures(t *testing.T) {
	manager := NewSourceHealthManager()
	now := time.Date(2026, 5, 11, 8, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }

	manager.RecordFailure(fanzaSourceName, errors.New("cloudflare challenge returned"))
	manager.RecordFailure(fanzaSourceName, errors.New("cloudflare challenge returned"))
	if manager.IsCoolingDown(fanzaSourceName) {
		t.Fatal("source should not cool down before threshold")
	}
	manager.RecordFailure(fanzaSourceName, errors.New("cloudflare challenge returned"))
	if !manager.IsCoolingDown(fanzaSourceName) {
		t.Fatal("source should cool down after threshold")
	}

	statuses := manager.Statuses(DefaultSourceRegistry())
	var fanza SupplementSourceHealth
	for _, status := range statuses {
		if status.Source == fanzaSourceName {
			fanza = status
			break
		}
	}
	if fanza.RuntimeStatus != "cooling_down" || fanza.LastErrorType != "cloudflare" || fanza.ConsecutiveFailures != 3 {
		t.Fatalf("fanza health = %+v", fanza)
	}

	manager.RecordSuccess(fanzaSourceName)
	if manager.IsCoolingDown(fanzaSourceName) {
		t.Fatal("success should clear cooldown")
	}
}

func TestClassifySupplementSourceError(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{err: context.DeadlineExceeded, want: "timeout"},
		{err: errors.New("Cloudflare challenge"), want: "cloudflare"},
		{err: errors.New(`Get "https://adult.contents.fc2.com/article/1234567/": Service Unavailable`), want: "http_status"},
		{err: errors.New("no high-confidence javbus candidate"), want: "no_candidate"},
		{err: errors.New("unexpected selector parse failure"), want: "parser_mismatch"},
	}
	for _, tc := range cases {
		if got := classifySupplementSourceError(tc.err); got != tc.want {
			t.Fatalf("classifySupplementSourceError(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestShouldRecordSupplementSourceFailureOnlyOnOutage(t *testing.T) {
	// 只有「不能导通」的来源故障才计入连续失败 → 触发降级/冷却。内容缺失(片库没这部片 /
	// 没这个演员)、解析漂移、未分类错误、取消都不该把健康来源 ban 掉。
	outage := []error{
		context.DeadlineExceeded,                                  // timeout
		errors.New("Cloudflare challenge"),                        // cloudflare
		errors.New(`Get "https://x/": Service Unavailable`),       // http_status
		errors.New("dial tcp 1.2.3.4:443: connection refused"),    // network
		errors.New("age verification required"),                   // age_verification
	}
	for _, err := range outage {
		if !shouldRecordSupplementSourceFailure(err) {
			t.Fatalf("outage %q should degrade source health", err)
		}
	}

	nonOutage := []error{
		errors.New("no high-confidence javbus candidate"), // no_candidate
		errors.New("javbus actress not found"),            // no_candidate
		errors.New("empty detail result"),                 // unknown — content miss
		errors.New("unexpected selector parse failure"),   // parser_mismatch
		context.Canceled,                                  // canceled
	}
	for _, err := range nonOutage {
		if shouldRecordSupplementSourceFailure(err) {
			t.Fatalf("non-outage %q must NOT degrade source health", err)
		}
	}
}

func TestSupplementJobRetryClassification(t *testing.T) {
	retryable := []error{
		context.DeadlineExceeded,
		errors.New("http status 503"),
		errors.New("network connection reset"),
		errors.New("cloudflare challenge"),
	}
	for _, err := range retryable {
		if !isRetryableSupplementJobError(err) {
			t.Fatalf("expected retryable error: %v", err)
		}
	}
	permanent := []error{
		errors.New("no high-confidence candidate"),
		errors.New("selector parse failure"),
		errors.New("age verification required"),
	}
	for _, err := range permanent {
		if isRetryableSupplementJobError(err) {
			t.Fatalf("expected permanent error: %v", err)
		}
	}
}

func TestSourceHealthManagerManualPauseAndResume(t *testing.T) {
	manager := NewSourceHealthManager()
	now := time.Date(2026, 5, 11, 8, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }

	status, err := manager.Pause(javbusSourceName, "site maintenance", time.Hour, DefaultSourceRegistry())
	if err != nil {
		t.Fatalf("Pause returned error: %v", err)
	}
	if status.RuntimeStatus != "paused" || status.LastErrorType != "manual_pause" {
		t.Fatalf("paused status = %+v", status)
	}
	if !manager.IsCoolingDown(javbusSourceName) {
		t.Fatal("manual pause should block source usage")
	}

	status, err = manager.Resume(javbusSourceName, DefaultSourceRegistry())
	if err != nil {
		t.Fatalf("Resume returned error: %v", err)
	}
	if status.RuntimeStatus != "healthy" || status.CooldownUntil != nil || status.LastErrorType != "" {
		t.Fatalf("resumed status = %+v", status)
	}
	if manager.IsCoolingDown(javbusSourceName) {
		t.Fatal("manual resume should unblock source usage")
	}
}

func TestNextAllDetailSourcesAvailableAtRequiresEverySourceCoolingDown(t *testing.T) {
	previous := supplementSourceHealth
	manager := NewSourceHealthManager()
	supplementSourceHealth = manager
	t.Cleanup(func() {
		supplementSourceHealth = previous
	})

	now := time.Date(2026, 5, 17, 8, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }
	for i := 0; i < sourceHealthCooldownFailures; i++ {
		manager.RecordFailure(fanzaSourceName, errors.New("context deadline exceeded"))
	}
	fanzaAvailableAt := now.Add(sourceHealthCooldownDuration)

	now = now.Add(time.Minute)
	for i := 0; i < sourceHealthCooldownFailures; i++ {
		manager.RecordFailure(jav321SourceName, errors.New("context deadline exceeded"))
	}

	got := nextAllDetailSourcesAvailableAt([]string{fanzaSourceName, jav321SourceName})
	if got == nil || !got.Equal(fanzaAvailableAt) {
		t.Fatalf("next available at = %v, want earliest cooldown %v", got, fanzaAvailableAt)
	}

	if got := nextAllDetailSourcesAvailableAt([]string{fanzaSourceName, mgstageSourceName}); got != nil {
		t.Fatalf("next available at = %v, want nil while one source is available", got)
	}
}

func TestSourceHealthStatusesIncludeAllKnownSources(t *testing.T) {
	manager := NewSourceHealthManager()
	statuses := manager.Statuses(DefaultSourceRegistry())
	seen := map[string]bool{}
	for _, status := range statuses {
		seen[status.Source] = true
	}
	for _, source := range allKnownSupplementSources() {
		if !seen[source] {
			t.Fatalf("source health statuses missing %s: %+v", source, statuses)
		}
	}
}
