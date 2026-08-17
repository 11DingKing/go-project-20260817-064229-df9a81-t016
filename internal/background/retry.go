package background

import (
	"context"
	"log"
	"time"

	"supplyfund/internal/service"
)

// RetryWorker periodically retries failed allocations.
// It is the background task that ensures failed disbursements due to
// account changes or transient conflicts are eventually retried.
type RetryWorker struct {
	svc      *service.Service
	interval time.Duration
	logger   *log.Logger
}

// NewRetryWorker creates a worker that retries failed allocations at the given interval.
func NewRetryWorker(svc *service.Service, interval time.Duration, logger *log.Logger) *RetryWorker {
	if logger == nil {
		logger = log.Default()
	}
	return &RetryWorker{svc: svc, interval: interval, logger: logger}
}

// Run starts the retry loop. It blocks until ctx is cancelled.
func (w *RetryWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.tick(ctx)
		}
	}
}

// tick performs one pass of retrying all failed allocations.
func (w *RetryWorker) tick(ctx context.Context) {
	pending, err := w.svc.ListPendingAllocations(ctx)
	if err != nil {
		w.logger.Printf("retry worker: list pending: %v", err)
		return
	}
	for _, alloc := range pending {
		if err := w.svc.RetryAllocation(ctx, alloc.ID, "retry-worker"); err != nil {
			w.logger.Printf("retry worker: alloc %s: %v", alloc.ID, err)
		}
	}
}

// RunOnce performs a single retry pass synchronously. Useful for testing.
func (w *RetryWorker) RunOnce(ctx context.Context) {
	w.tick(ctx)
}
