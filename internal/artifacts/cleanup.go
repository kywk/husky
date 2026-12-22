package artifacts

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/metrics"
	"husky/internal/server"
)

func (s *Service) RegisterCleanup(worker *server.Worker) error {
	if s.objects == nil {
		return nil
	}
	return worker.RegisterJob("deployment-artifact-cleanup", func(ctx context.Context) error {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		beat := metrics.Loop(ctx, 10*time.Minute)
		for ctx.Err() == nil {
			err := s.cleanup(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Error("deployment artifact cleanup failed", "error", err)
			}
			beat(err)
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
			}
		}
		return nil
	})
}

func (s *Service) cleanup(ctx context.Context) error {
	const batchSize = 64
	stagingErr := s.removeDue(ctx, batchSize, `SELECT object_key::text FROM deployment_artifact_staging
		WHERE lease_until <= statement_timestamp() ORDER BY lease_until, object_key LIMIT 1 FOR UPDATE SKIP LOCKED`,
		`DELETE FROM deployment_artifact_staging WHERE object_key = $1`)
	if stagingErr != nil {
		return stagingErr
	}
	return s.removeDue(ctx, batchSize, `SELECT object_key::text FROM deployment_artifacts
		WHERE state = 'available' AND expires_at <= statement_timestamp() ORDER BY expires_at, id LIMIT 1 FOR UPDATE SKIP LOCKED`,
		`UPDATE deployment_artifacts SET state = 'expired', object_key = NULL WHERE object_key = $1`)
}

// existence is implemented by the directory store. Cleanup uses it to tell a
// published object that vanished apart from one it removes itself.
type existence interface {
	Exists(context.Context, string) (bool, error)
}

func (s *Service) removeDue(ctx context.Context, limit int, selectKey, update string) error {
	for range limit {
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			var key string
			if err := tx.QueryRow(ctx, selectKey).Scan(&key); err != nil {
				return err
			}
			// Published objects must be visible on a verified root before they
			// are marked expired; a missing one is recorded, never assumed gone.
			if check, ok := s.objects.(existence); ok && strings.Contains(update, "deployment_artifacts") {
				found, err := check.Exists(ctx, key)
				if err != nil {
					return err
				}
				if !found {
					s.recordAnomaly(ctx, "", key, "missing_on_cleanup")
				}
			}
			if err := s.objects.Remove(ctx, key); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, update, key)
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return nil
}
