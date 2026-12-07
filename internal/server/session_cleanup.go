package server

import (
	"context"
	"log/slog"
	"time"

	"husky/internal/metrics"
	"husky/internal/store"
)

const (
	sessionRetention       = 7 * 24 * time.Hour
	sessionCleanupInterval = time.Hour
	sessionCleanupBatch    = 1000
)

// RegisterSessionCleanup 讓 worker 分批清除超過保留期的工作階段。
func RegisterSessionCleanup(worker *Worker, db *store.Store) error {
	return worker.RegisterJob("session-cleanup", func(ctx context.Context) error {
		tick := time.NewTicker(sessionCleanupInterval)
		defer tick.Stop()
		beat := metrics.Loop(ctx, sessionCleanupInterval+10*time.Minute)
		for ctx.Err() == nil {
			var failure error
			for {
				deleted, err := db.DeleteStaleSessions(ctx, sessionRetention, sessionCleanupBatch)
				failure = err
				if err != nil && ctx.Err() == nil {
					slog.Error("session cleanup failed", "error", err)
				}
				if err != nil || deleted < sessionCleanupBatch {
					break
				}
			}
			beat(failure)
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
			}
		}
		return nil
	})
}
