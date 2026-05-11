package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSourceBudgetManagerLimitsConcurrentSourceUse(t *testing.T) {
	manager := NewSourceBudgetManager(1)
	ctx := context.Background()
	release, err := manager.Acquire(ctx, fanzaSourceName)
	if err != nil {
		t.Fatalf("first acquire returned error: %v", err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if _, err := manager.Acquire(waitCtx, fanzaSourceName); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second acquire error = %v, want deadline exceeded", err)
	}

	release()
	releaseAgain, err := manager.Acquire(ctx, fanzaSourceName)
	if err != nil {
		t.Fatalf("acquire after release returned error: %v", err)
	}
	releaseAgain()
}

func TestSourceBudgetManagerIgnoresAllSource(t *testing.T) {
	manager := NewSourceBudgetManager(1)
	ctx := context.Background()
	releaseA, err := manager.Acquire(ctx, allSourceName)
	if err != nil {
		t.Fatalf("first all acquire returned error: %v", err)
	}
	defer releaseA()
	releaseB, err := manager.Acquire(ctx, allSourceName)
	if err != nil {
		t.Fatalf("second all acquire returned error: %v", err)
	}
	releaseB()
}

func TestSourceBudgetAdvisoryKeyIsStableAndSourceSpecific(t *testing.T) {
	fanzaKey := sourceBudgetAdvisoryKey(fanzaSourceName)
	if fanzaKey == 0 {
		t.Fatal("fanza advisory key should not be zero")
	}
	if got := sourceBudgetAdvisoryKey("FANZA"); got != fanzaKey {
		t.Fatalf("normalized fanza key = %d, want %d", got, fanzaKey)
	}
	if got := sourceBudgetAdvisoryKey(javbusSourceName); got == fanzaKey {
		t.Fatalf("javbus advisory key = %d, want different from fanza", got)
	}
}

func TestSourceBudgetManagerStatusesIncludeActiveCounts(t *testing.T) {
	manager := NewSourceBudgetManager(2)
	release, err := manager.Acquire(context.Background(), fanzaSourceName)
	if err != nil {
		t.Fatalf("Acquire returned error: %v", err)
	}
	defer release()

	statuses := manager.Statuses(DefaultSourceRegistry())
	seen := map[string]SupplementSourceBudgetStatus{}
	for _, status := range statuses {
		seen[status.Source] = status
	}
	fanza := seen[fanzaSourceName]
	if fanza.LocalActive != 1 || fanza.LocalLimit != 2 || fanza.GlobalLockEnabled {
		t.Fatalf("fanza budget status = %+v", fanza)
	}
	if _, ok := seen[fc2SourceName]; !ok {
		t.Fatalf("budget statuses missing fc2: %+v", statuses)
	}
}
