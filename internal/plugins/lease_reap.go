package plugins

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Reap never requeues a job once Started has committed. Without that
// acknowledgement the client cannot launch a container or request delivery.
func (b Backend) Reap(ctx context.Context) error {
	for {
		found := false
		err := pgx.BeginFunc(ctx, b.DB.Pool(), func(tx pgx.Tx) error {
			j := leasedJob{scope: scope{ctx: ctx, db: b.DB, tx: tx}}
			err := tx.QueryRow(ctx, `SELECT id,workspace_id::text,board_scope,state,generation,manifest
 FROM plugin_jobs WHERE state IN ('preparing','running') AND expires_at<=clock_timestamp()
 ORDER BY expires_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&j.id, &j.workspace, &j.board, &j.state, &j.generation, &j.plan)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			found = true
			next := expiredState(j.state, j.generation)
			if next == "queued" {
				_, err = tx.Exec(ctx, `UPDATE plugin_jobs SET state='queued',runner=NULL,expires_at=NULL,updated_at=clock_timestamp() WHERE id=$1`, j.id)
				if err != nil {
					return err
				}
				return j.saveState("queued", nil, "", "")
			}
			_, err = tx.Exec(ctx, `UPDATE plugin_jobs SET state=$2,expires_at=NULL,reserved_bytes=0,updated_at=clock_timestamp() WHERE id=$1`, j.id, next)
			if err != nil {
				return err
			}
			stepState := "skipped"
			if next == "unknown" {
				stepState = "unknown"
			}
			return j.publish(next, interruptedSteps(j.plan, stepState, "lease_expired"), "", "lease_expired")
		})
		if err != nil || !found {
			return err
		}
	}
}

func expiredState(state string, generation int64) string {
	if state != "preparing" {
		return "unknown"
	}
	if generation >= 3 {
		return "failed"
	}
	return "queued"
}
