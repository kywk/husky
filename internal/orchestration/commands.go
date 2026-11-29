package orchestration

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/store"
)

func (s *Store) RequestReconcile(ctx context.Context, boardID string, env domain.Environment, now time.Time) error {
	switch env {
	case domain.EnvDEV, domain.EnvSIT, domain.EnvUAT:
	default:
		return fmt.Errorf("%w: unknown deployment environment", store.ErrInvalid)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockBoard(ctx, tx, boardID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO orchestration_environments(board_id, environment, observation_at) VALUES ($1,$2,$3)
			ON CONFLICT (board_id, environment) DO UPDATE SET observation_at = EXCLUDED.observation_at
		`, boardID, env, now)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE orchestration_runs r SET next_action_at = LEAST(r.next_action_at, $3)
			  FROM orchestration_environments e WHERE e.board_id = $1 AND e.environment = $2 AND r.id = e.active_run_id
		`, boardID, env, now)
		return err
	})
}

func (s *Store) RetryRun(ctx context.Context, boardID, runID string, now time.Time) error {
	if _, err := uuid(runID); err != nil {
		return err
	}
	now = dbTime(now)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockBoard(ctx, tx, boardID); err != nil {
			return err
		}
		var configured bool
		if err := tx.QueryRow(ctx, `SELECT line_id IS NOT NULL FROM orchestration_runs WHERE board_id = $1 AND id = $2`, boardID, runID).
			Scan(&configured); err != nil {
			return err
		}
		if configured {
			return retryLineRun(ctx, tx, boardID, runID, now)
		}
		var listID string
		var status domain.RunStatus
		var archived, hasNewerWork bool
		err := tx.QueryRow(ctx, `
			SELECT r.list_id::text, r.status, l.archived_at IS NOT NULL,
			       EXISTS (SELECT 1 FROM rebuild_intents i WHERE i.list_id = r.list_id)
			       OR EXISTS (SELECT 1 FROM orchestration_runs next
			            WHERE next.list_id = r.list_id AND (next.created_at, next.id) > (r.created_at, r.id))
			  FROM orchestration_runs r JOIN board_lists l ON l.id = r.list_id
			 WHERE r.id = $1 AND r.board_id = $2
		`, runID, boardID).Scan(&listID, &status, &archived, &hasNewerWork)
		if err != nil {
			return err
		}
		switch status {
		case domain.RunRefSyncPending:
			_, err := tx.Exec(ctx, `
				UPDATE orchestration_runs SET next_action_at = LEAST(next_action_at, $2),
				       fixed_ref_expected_sha = CASE WHEN lease_until > $2 THEN fixed_ref_expected_sha END
				 WHERE id = $1
			`, runID, now)
			return err
		case domain.RunDeploying, domain.RunAwaitingReconciliation:
			_, err := tx.Exec(ctx, `UPDATE orchestration_runs SET next_action_at = LEAST(next_action_at, $2) WHERE id = $1`,
				runID, now)
			return err
		case domain.RunFailed, domain.RunBlocked, domain.RunSuperseded:
			if !archived && !hasNewerWork {
				return store.QueueRebuild(ctx, tx, boardID, listID, now)
			}
		}
		return nil
	})
}
