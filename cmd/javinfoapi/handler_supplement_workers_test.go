package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSupplementJobShutdownCancellationIsNotProviderFailure(t *testing.T) {
	parentCtx, cancel := context.WithCancel(context.Background())
	cancel()

	if !isSupplementJobShutdownCancellation(parentCtx, context.Canceled) {
		t.Fatal("shutdown cancellation should be recognized")
	}
	if shouldRecordSupplementSourceFailure(context.Canceled) {
		t.Fatal("context.Canceled should not be recorded as provider failure")
	}
	if isRetryableSupplementJobError(context.Canceled) {
		t.Fatal("context.Canceled should not consume retry budget")
	}
	if got := classifySupplementSourceError(context.Canceled); got != "canceled" {
		t.Fatalf("classifySupplementSourceError(context.Canceled) = %q, want canceled", got)
	}
}

func TestSupplementJobShutdownCancellationRequiresParentCancellation(t *testing.T) {
	if isSupplementJobShutdownCancellation(context.Background(), context.Canceled) {
		t.Fatal("request cancellation without parent shutdown should not be treated as worker shutdown")
	}

	parentCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if isSupplementJobShutdownCancellation(parentCtx, errors.New("parse failed")) {
		t.Fatal("non-cancellation error should not be treated as worker shutdown")
	}
}

func TestSupplementJobWorkerGroupWaitContext(t *testing.T) {
	done := make(chan struct{})
	group := &supplementJobWorkerGroup{done: done}
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if group.WaitContext(ctx) {
		t.Fatal("WaitContext should return false when context expires before workers finish")
	}

	close(done)
	if !group.WaitContext(context.Background()) {
		t.Fatal("WaitContext should return true after workers finish")
	}
}
