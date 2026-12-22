// Package sweeper runs the background cleanup. Correctness never depends on it
// (ADR-003).
package sweeper

import (
	"context"
	"log/slog"
	"time"
)

// Sweeper does one round of cleanup.
type Sweeper interface {
	Sweep(ctx context.Context) (expired, purged int, err error)
}

// Run sweeps every interval until ctx is cancelled. Failures are logged and the
// next round retries.
func Run(ctx context.Context, logger *slog.Logger, interval time.Duration, target Sweeper) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		expired, purged, err := target.Sweep(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			logger.WarnContext(ctx, "sweep failed", "error", err)
		case expired > 0 || purged > 0:
			logger.DebugContext(ctx, "swept", "holds_expired", expired, "keys_purged", purged)
		}
	}
}
