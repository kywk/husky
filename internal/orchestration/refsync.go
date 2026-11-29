package orchestration

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"husky/internal/domain"
	"husky/internal/provider"
)

func (w *Worker) syncRef(ctx context.Context, run runLease) error {
	conn, err := w.store.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	target := targetPath(run.env, run.releaseKey)
	lockEnv := string(run.env)
	// Resume a migrated sync with the original ref, expected SHA and lock key.
	if run.env == domain.EnvSIT && strings.HasPrefix(run.previewRef, "refs/heads/preview/qas/") {
		target, lockEnv = "qas", "QAS"
	}
	// Keep a session lock across the Git comparison and write. A new worker can
	// claim an expired DB lease but must wait for this write before updating the ref.
	lockKey := "husky/fixed-ref/" + run.boardID + "/" + lockEnv
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, lockKey).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		now := w.now()
		return deferRefSync(ctx, conn, run, now, now.Add(w.retry), "等待固定分支同步")
	}
	defer unlockRef(conn, lockKey)
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		return updateLeased(ctx, tx, run, w.now())
	}); err != nil {
		return err
	}

	ref := "refs/heads/husky/" + target
	call, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	head, found, readErr := w.repository.LookupRef(call, run.repo, ref)
	if readErr != nil || (found && head == "") {
		now := w.now()
		return deferRefSync(ctx, conn, run, now, now.Add(w.retry), "已部署，等待讀取固定分支")
	}
	if found && head == run.candidate {
		return completeRefSync(ctx, conn, run, w.now())
	}
	if !found {
		head = ""
	}
	if run.fixedExpected == nil {
		err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if err := updateLeased(ctx, tx, run, w.now()); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE orchestration_runs SET fixed_ref_expected_sha = $2 WHERE id = $1`, run.id, head)
			return err
		})
		if err != nil {
			return err
		}
		run.fixedExpected = &head
	}
	if head != *run.fixedExpected {
		now := w.now()
		return deferRefSync(ctx, conn, run, now, now.Add(w.retry), "固定分支已變更，請核對後重試同步")
	}
	if err := w.git.CompareAndSwapRef(call, run.repo, provider.RefUpdate{
		Ref: ref, ExpectedSHA: *run.fixedExpected, NewSHA: run.candidate,
	}); err != nil {
		now := w.now()
		return deferRefSync(ctx, conn, run, now, now.Add(w.retry), "已部署，固定分支待同步")
	}
	head, found, readErr = w.repository.LookupRef(call, run.repo, ref)
	if readErr != nil || !found || head != run.candidate {
		now := w.now()
		return deferRefSync(ctx, conn, run, now, now.Add(w.retry), "已部署，等待核對固定分支 SHA")
	}
	return completeRefSync(ctx, conn, run, w.now())
}

func unlockRef(conn *pgxpool.Conn, key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var unlocked bool
	if err := conn.QueryRow(ctx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, key).Scan(&unlocked); err != nil || !unlocked {
		_ = conn.Hijack().Close(ctx)
	}
}

func deferRefSync(ctx context.Context, conn *pgxpool.Conn, run runLease, now, next time.Time, reason string) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := updateLeased(ctx, tx, run, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE orchestration_runs SET reason = $2, next_action_at = $3, lease_until = NULL WHERE id = $1
		`, run.id, reason, next)
		return err
	})
}

func completeRefSync(ctx context.Context, conn *pgxpool.Conn, run runLease, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := updateLeased(ctx, tx, run, now); err != nil {
			return err
		}
		var operationID string
		err := tx.QueryRow(ctx, `
			UPDATE orchestration_environments e SET active_run_id = NULL, blocking_run_id = NULL
			  FROM orchestration_dispatches request
			 WHERE e.board_id = $1 AND e.environment = $2 AND e.active_run_id = $3
			   AND request.operation_id = e.current_operation_id AND request.run_id = $3
			 RETURNING request.operation_id
		`, run.boardID, run.env, run.id).Scan(&operationID)
		if err != nil {
			return err
		}
		if err := rebuildDownstream(ctx, tx, run.boardID, run.env, now); err != nil {
			return err
		}
		if err := confirmPhysicalVersion(ctx, tx, run.boardID, run.target, operationID, run.env, now); err != nil {
			return err
		}
		if err := releasePhysicalRun(ctx, tx, run); err != nil {
			return err
		}
		return setRunStatus(ctx, tx, run.id, domain.RunSucceeded, "", &now)
	})
}

func (w *Worker) cleanupPreview(ctx context.Context, run runLease) error {
	call, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	sha, found, err := w.repository.LookupRef(call, run.repo, run.previewRef)
	if err == nil && found && sha == run.candidate {
		err = w.git.CompareAndSwapRef(call, run.repo, provider.RefUpdate{Ref: run.previewRef, ExpectedSHA: sha})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now := w.now()
	var next *time.Time
	if err != nil {
		retry := now.Add(w.retry)
		next = &retry
	}
	return w.store.runTransaction(ctx, run, now, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE orchestration_runs SET next_action_at = $2, lease_until = NULL WHERE id = $1`, run.id, next)
		return err
	})
}
