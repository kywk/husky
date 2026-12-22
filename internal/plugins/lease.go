package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"husky/internal/pluginrunner"
	"husky/internal/pluginsource"
	"husky/internal/plugintransport"
	"husky/internal/store"
)

type Backend struct {
	DB      *store.Store
	Prepare func(context.Context, *plugintransport.Job, pluginsource.Event) error
	// Draining stops new claims on this replica while renewals, starts,
	// deliveries and completions continue until the listener closes.
	Draining func() bool
}

func leasePool(runner string) (string, error) {
	var bindings map[string]string
	if runner == "" || json.Unmarshal([]byte(os.Getenv("HUSKY_PLUGINS_RUNNERS")), &bindings) != nil || bindings[runner] == "" {
		return "", conflict("runner_unavailable")
	}
	return bindings[runner], nil
}

type leasedJob struct {
	scope
	id, state  string
	plan       pluginrunner.Plan
	digest     []byte
	generation int64
}

func (j *leasedJob) saveState(state string, steps []object, check string, reason string) error {
	d, err := j.get(j.board, "run", j.id)
	if err != nil {
		return err
	}
	d["execution"] = state
	if steps != nil {
		d["steps"] = steps
		d["check"] = check
	}
	if reason != "" {
		d["reason"] = reason
	}
	_, err = j.save(j.board, "run", j.id, number(d["revision"]), d)
	return err
}

// Keep the scheduling decision short. The claim lock serializes the count
// and reservation across worker processes. Preparation never holds a DB lock.
const claimSQL = `
SELECT j.id,j.workspace_id::text,j.board_scope,j.family,j.manifest,j.evidence
FROM plugin_jobs j
JOIN plugin_current pool ON pool.workspace_id=j.workspace_id AND pool.board_scope=''
 AND pool.kind='runner' AND pool.id=$1 AND COALESCE(pool.data->>'status','bound')='bound'
LEFT JOIN (
 SELECT workspace_id,count(*) FILTER (WHERE state IN ('preparing','running')) active,
 max(updated_at) FILTER (WHERE generation>0) last_use
 FROM plugin_jobs GROUP BY workspace_id
) usage_by_ws ON usage_by_ws.workspace_id=j.workspace_id
WHERE j.state='queued' AND EXISTS(SELECT 1 FROM plugin_current r WHERE r.workspace_id=j.workspace_id AND r.board_scope=j.board_scope AND r.kind='run' AND r.id=j.id AND CASE WHEN r.data->>'kind'='automatic' THEN $3::boolean ELSE $4::boolean END) AND usage_by_ws.active < (pool.data->>'concurrency')::bigint
 AND (j.generation=0 OR j.updated_at + CASE WHEN j.generation=1 THEN interval '15 seconds' ELSE interval '60 seconds' END <=clock_timestamp())
 AND NOT EXISTS (SELECT 1 FROM plugin_jobs busy WHERE busy.runner=$2 AND busy.state IN ('preparing','running'))
ORDER BY usage_by_ws.last_use NULLS FIRST,j.created_at,j.id
LIMIT 1 FOR UPDATE OF j SKIP LOCKED`

func (b Backend) Claim(ctx context.Context, runner string, q plugintransport.ClaimRequest) (_ *plugintransport.Job, err error) {
	defer func() { err = machineError(err) }()
	var pool string
	pool, err = leasePool(runner)
	if err != nil || pool != q.PoolID || q.Capacity < 1 || q.Capacity > 32 {
		return nil, conflict("runner_unavailable")
	}
	if b.Draining != nil && b.Draining() {
		return nil, nil
	}
	var job plugintransport.Job
	var evidence pluginsource.Event
	err = pgx.BeginFunc(ctx, b.DB.Pool(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plugin/claim',0))"); err != nil {
			return err
		}
		tag, nodeErr := tx.Exec(ctx, `UPDATE plugin_nodes SET heartbeat=now() WHERE id=$1 AND pool=$2 AND platform=$3 AND capacity>=$4 AND NOT draining`, runner, pool, q.Platform, q.Capacity)
		if nodeErr != nil {
			return nodeErr
		}
		if tag.RowsAffected() != 1 {
			return nil
		}
		j := leasedJob{scope: scope{ctx: ctx, tx: tx, db: b.DB}}
		var family string
		err := tx.QueryRow(ctx, claimSQL, pool, runner, enabled("CATALOG") && enabled("AUTOMATIC"), enabled("CATALOG") && enabled("MANUAL")).Scan(&j.id, &j.workspace, &j.board, &family, &job.Plan, &evidence)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		job.AttemptID = j.id
		job.Plan.WorkspaceID = j.workspace
		job.Plan.AttemptID = j.id
		job.Plan.FamilyID = family
		err = tx.QueryRow(ctx, `UPDATE plugin_jobs SET state='preparing',runner=$2,generation=generation+1,
 expires_at=clock_timestamp()+interval '60 seconds',updated_at=clock_timestamp()
 WHERE id=$1 RETURNING generation,expires_at`, j.id, runner).Scan(&job.LeaseGeneration, &job.ExpiresAt)
		if err != nil {
			return err
		}
		return j.saveState("preparing", nil, "", "")
	})
	if err != nil || job.AttemptID == "" {
		return nil, err
	}

	// Leave time for the 45s HTTP claim response and release the reservation
	// even when the polling client goes away during preparation.
	prep, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	lease := job.Lease
	if b.Prepare == nil || b.Prepare(prep, &job, evidence) != nil || prep.Err() != nil {
		cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer done()
		return nil, b.Complete(cleanup, runner, lease, plugintransport.Report{Failure: "prepare_failed", Result: pluginrunner.Result{Execution: "failed"}})
	}
	// Recheck the binding and lease after slow I/O, before releasing inputs.
	job.ExpiresAt, err = b.Heartbeat(ctx, runner, lease)
	if err != nil {
		return nil, err
	}
	return &job, nil
}

// lockLease checks the current workspace binding as well as the certificate
// mapping. A completed generation is readable only for exact report replay.
func (b Backend) lockLease(ctx context.Context, tx pgx.Tx, runner string, l plugintransport.Lease, replay bool) (*leasedJob, error) {
	pool, err := leasePool(runner)
	if err != nil {
		return nil, err
	}
	j := &leasedJob{scope: scope{ctx: ctx, tx: tx, db: b.DB}, id: l.AttemptID, generation: l.LeaseGeneration}
	err = tx.QueryRow(ctx, `SELECT j.workspace_id::text,j.board_scope,j.state,j.report_digest
 FROM plugin_jobs j JOIN plugin_current p ON p.workspace_id=j.workspace_id AND p.board_scope=''
 AND p.kind='runner' AND p.id=$4 AND COALESCE(p.data->>'status','bound')='bound' AND (p.data->>'concurrency')::bigint>0
 WHERE j.id=$1 AND j.runner=$2 AND j.generation=$3 AND j.generation>0
 AND ((j.state IN ('preparing','running') AND j.expires_at>clock_timestamp()) OR ($5 AND j.report_digest IS NOT NULL))
 FOR UPDATE OF j`, j.id, runner, l.LeaseGeneration, pool, replay).Scan(&j.workspace, &j.board, &j.state, &j.digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, conflict("stale_lease")
	}
	return j, err
}

func (b Backend) Heartbeat(ctx context.Context, runner string, l plugintransport.Lease) (time.Time, error) {
	var until time.Time
	err := machineError(pgx.BeginFunc(ctx, b.DB.Pool(), func(tx pgx.Tx) error {
		j, err := b.lockLease(ctx, tx, runner, l, false)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE plugin_jobs SET expires_at=clock_timestamp()+interval '60 seconds',updated_at=clock_timestamp()
 WHERE id=$1 AND expires_at>clock_timestamp() RETURNING expires_at`, j.id).Scan(&until)
	}))
	return until, err
}

func (b Backend) Started(ctx context.Context, runner string, l plugintransport.Lease) error {
	return machineError(pgx.BeginFunc(ctx, b.DB.Pool(), func(tx pgx.Tx) error {
		j, err := b.lockLease(ctx, tx, runner, l, false)
		if err != nil {
			return err
		}
		if j.state == "running" {
			return nil
		}
		tag, err := tx.Exec(ctx, `UPDATE plugin_jobs SET state='running',updated_at=clock_timestamp() WHERE id=$1 AND expires_at>clock_timestamp()`, j.id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return conflict("stale_lease")
		}
		return j.saveState("running", nil, "", "")
	}))
}
func NewBackend(db *store.Store) Backend { b := Backend{DB: db}; b.Prepare = b.prepare; return b }
