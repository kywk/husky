package controlcenter

import (
	"context"
	"log/slog"
	"time"

	"husky/internal/metrics"
	"husky/internal/server"
	"husky/internal/store"
)

func RegisterJobs(runtime *server.Worker, db *store.Store) error {
	return runtime.RegisterJob("control-center-snapshots", func(ctx context.Context) error {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		beat := metrics.Loop(ctx, 5*time.Minute)
		for {
			err := expireSnapshots(ctx, db)
			if err != nil && ctx.Err() == nil {
				slog.Error("expire control center snapshots", "error", err)
			}
			beat(err)
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
			}
		}
	})
}

func expireSnapshots(ctx context.Context, db *store.Store) error {
	for {
		tag, err := db.Pool().Exec(ctx, `
			DELETE FROM control_center_read_snapshots WHERE id IN (
			    SELECT id FROM control_center_read_snapshots WHERE expires_at <= statement_timestamp()
			    ORDER BY expires_at, id LIMIT 100 FOR UPDATE SKIP LOCKED
			)
		`)
		if err != nil || tag.RowsAffected() < 100 {
			return err
		}
	}
}
