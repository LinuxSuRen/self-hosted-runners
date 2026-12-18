package realtime

import (
	"context"
	"log/slog"
	"time"
)

// RunStatusMonitor periodically refreshes node status while at least one SSE
// client is connected. It returns immediately when interval <= 0 (disabled).
// Refreshes are serial: a slow refresh simply delays the next tick.
func RunStatusMonitor(
	ctx context.Context,
	hub *Hub,
	interval time.Duration,
	refresh func(context.Context) error,
	logger *slog.Logger,
) {
	if interval <= 0 || hub == nil || refresh == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	lastRefresh := time.Now()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if !hub.HasSubscribers() {
				// No live view: skip the remote probes entirely.
				continue
			}
			if now.Sub(lastRefresh) < interval {
				continue
			}
			if err := refresh(ctx); err != nil {
				logger.Warn("background status refresh failed", "error", err)
			}
			lastRefresh = time.Now()
		}
	}
}
