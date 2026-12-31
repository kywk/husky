package orchestration

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/message"
	"husky/internal/provider"
	"husky/internal/store"
	"husky/internal/webhooks"
)

type runLease struct {
	repoScope
	id            string
	listID        string
	generation    int64
	status        domain.RunStatus
	env           domain.Environment
	target        string
	releaseKey    string
	previewRef    string
	successRef    string
	targetConfig  *domain.TargetConfig
	candidate     string
	snapshot      domain.RunSnapshot
	fixedExpected *string
	lineID        string
	stageID       string
	configVersion int64
	artifact      string
	fromCandidate bool
	priorAttempt  bool
}

func (s *Store) claimRun(ctx context.Context, now, until time.Time) (runLease, error) {
	var run runLease
	const legacyTarget = `COALESCE(NULLIF(r.target_environment, ''), ` +
		`CASE r.environment WHEN 'DEV' THEN b.dev_environment WHEN 'SIT' THEN b.sit_environment ELSE b.uat_environment END)`
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT b.id::text, `+repositoryColumns+`, r.base_ref, r.id::text, `+legacyTarget+`
			  FROM orchestration_runs r
			  JOIN boards b ON b.id = r.board_id `+repositoryJoins+`
			 WHERE r.next_action_at <= $1
			   AND (r.lease_until IS NULL OR r.lease_until <= $1)
			   AND (r.status NOT IN ('merging','deploying','awaiting_reconciliation','ref_sync_pending') OR NOT EXISTS (
			       SELECT 1 FROM orchestration_target_reservations p
			        WHERE p.board_id = b.id AND p.target_environment = `+legacyTarget+` AND p.run_id IS DISTINCT FROM r.id
			   ))
			 ORDER BY r.next_action_at, r.created_at, r.id
			 LIMIT 1 FOR UPDATE OF b SKIP LOCKED
		`, now).Scan(append(run.fields(), &run.id, &run.target)...)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			UPDATE orchestration_runs SET lease_generation = lease_generation + 1, lease_until = $2
			 WHERE id = $1 AND next_action_at <= $3
			   AND (lease_until IS NULL OR lease_until <= $3)
			 RETURNING lease_generation, COALESCE(list_id::text, ''), status, environment, release_key, preview_ref,
			           success_ref, candidate_sha, snapshot, fixed_ref_expected_sha, COALESCE(line_id, ''), COALESCE(stage_id, ''),
			           COALESCE(config_revision, 0), artifact_id, candidate_run_id IS NOT NULL,
			           EXISTS (SELECT 1 FROM orchestration_dispatches d WHERE d.run_id = orchestration_runs.id AND NOT d.publication),
			           target_config
		`, run.id, until, now).Scan(&run.generation, &run.listID, &run.status, &run.env, &run.releaseKey,
			&run.previewRef, &run.successRef, &run.candidate, &run.snapshot, &run.fixedExpected, &run.lineID, &run.stageID,
			&run.configVersion, &run.artifact, &run.fromCandidate, &run.priorAttempt, &run.targetConfig)
		if err != nil {
			return err
		}
		switch run.status {
		case domain.RunMerging, domain.RunDeploying, domain.RunAwaitingReconciliation, domain.RunRefSyncPending:
			return reservePhysicalTarget(ctx, tx, run.boardID, run.target, &run.id, nil)
		}
		return nil
	})
	return run, err
}

// Every run writer rechecks the generation after taking the board lock.
func updateLeased(ctx context.Context, tx pgx.Tx, run runLease, now time.Time) error {
	if err := lockBoard(ctx, tx, run.boardID); err != nil {
		return err
	}
	var id string
	err := tx.QueryRow(ctx, `
		SELECT id::text FROM orchestration_runs
		 WHERE id = $1 AND board_id = $2 AND lease_generation = $3 AND status = $4 AND lease_until > $5
	`, run.id, run.boardID, run.generation, run.status, now).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errLeaseLost
	}
	return err
}

func (s *Store) runTransaction(ctx context.Context, run runLease, now time.Time, update func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := updateLeased(ctx, tx, run, now); err != nil {
			return err
		}
		return update(tx)
	})
}

func (s *Store) deferRun(ctx context.Context, run runLease, now, next time.Time, reason message.Message) error {
	return s.runTransaction(ctx, run, now, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE orchestration_runs SET next_action_at = $2, lease_until = NULL, reason = $3, reason_message = $4 WHERE id = $1
		`, run.id, next, reason.Reason, reason)
		return err
	})
}

var errStepReport = errors.New("git executor returned inconsistent merge steps")

func (s *Store) recordStep(ctx context.Context, run runLease, now time.Time, ordinal int, report domain.MergeStep) error {
	conflicts := append([]string{}, report.ConflictFiles...)
	slices.Sort(conflicts)
	return s.runTransaction(ctx, run, now, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE orchestration_merge_steps SET status = $3, result_sha = $4, conflict_files = $5
			 WHERE run_id = $1 AND ordinal = $2
			   AND (status = 'pending' OR (status = $3 AND result_sha = $4 AND conflict_files = $5))
		`, run.id, ordinal, report.Status, report.ResultSHA, conflicts)
		if err == nil && tag.RowsAffected() != 1 {
			return errStepReport
		}
		return err
	})
}

func (w *Worker) build(ctx context.Context, run runLease) error {
	expected := initialSteps(run.snapshot)
	ordinal := 0
	lastSHA := run.snapshot.BaseSHA
	var stopped domain.MergeStepStatus
	var callbackErr error
	call, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	candidate, buildErr := w.git.Build(call, run.repo, run.previewRef, run.snapshot, func(step domain.MergeStep) error {
		if callbackErr != nil {
			return callbackErr
		}
		if ordinal >= len(expected) || stopped != "" || !matchesStep(expected[ordinal], step) {
			callbackErr = errStepReport
			return callbackErr
		}
		callbackErr = w.store.recordStep(call, run, w.now(), ordinal, step)
		if callbackErr != nil {
			return callbackErr
		}
		ordinal++
		if step.Status == domain.StepMerged {
			lastSHA = step.ResultSHA
		} else {
			stopped = step.Status
		}
		return nil
	})
	if callbackErr != nil && !errors.Is(callbackErr, errStepReport) {
		return callbackErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now := w.now()
	switch {
	case callbackErr != nil:
		return w.store.stopBuild(ctx, run, now, domain.RunFailed, message.BuildReportMismatch)
	case stopped == domain.StepConflict:
		return w.store.stopBuild(ctx, run, now, domain.RunBlocked, message.MergeConflict)
	case stopped == domain.StepMissingBranch:
		return w.store.stopBuild(ctx, run, now, domain.RunBlocked, message.SourceBranchDeleted)
	case buildErr != nil || stopped != "" || candidate == "" || candidate != lastSHA || ordinal != len(expected):
		return w.store.stopBuild(ctx, run, now, domain.RunFailed, message.BuildFailed)
	}
	return w.store.runTransaction(ctx, run, now, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE orchestration_runs
			   SET candidate_sha = $2, next_action_at = $3, lease_until = NULL, reason = '' WHERE id = $1
		`, run.id, candidate, now)
		return err
	})
}

func matchesStep(expected, reported domain.MergeStep) bool {
	if reported.Kind != expected.Kind || reported.CardID != expected.CardID || reported.InputSHA != expected.InputSHA {
		return false
	}
	switch reported.Status {
	case domain.StepMerged:
		return reported.ResultSHA != ""
	case domain.StepConflict, domain.StepMissingBranch, domain.StepFailed:
		return true
	default:
		return false
	}
}

func (s *Store) stopBuild(ctx context.Context, run runLease, now time.Time, status domain.RunStatus, reason message.Message) error {
	return s.runTransaction(ctx, run, now, func(tx pgx.Tx) error {
		if run.lineID != "" {
			if err := blockPhysicalTarget(ctx, tx, run); err != nil {
				return err
			}
		}
		if err := stopRun(ctx, tx, run, status, reason, nil); err != nil {
			return err
		}
		if status == domain.RunBlocked {
			return webhooks.RecordMergeFailure(ctx, tx, run.id, now)
		}
		return nil
	})
}

func stopRun(ctx context.Context, tx pgx.Tx, run runLease, status domain.RunStatus, reason message.Message, next *time.Time) error {
	if err := releasePhysicalRun(ctx, tx, run); err != nil {
		return err
	}
	if run.lineID != "" {
		return setRunStatus(ctx, tx, run.id, status, reason, next)
	}
	var blockingID *string
	if status == domain.RunFailed || status == domain.RunBlocked {
		blockingID = &run.id
	}
	tag, err := tx.Exec(ctx, `
		UPDATE orchestration_environments SET active_run_id = NULL,
		       blocking_run_id = COALESCE($4, blocking_run_id)
		 WHERE board_id = $1 AND environment = $2 AND active_run_id = $3
	`, run.boardID, run.env, run.id, blockingID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("run %s lost its environment reservation", run.id)
	}
	return setRunStatus(ctx, tx, run.id, status, reason, next)
}

func setRunStatus(ctx context.Context, tx pgx.Tx, runID string, status domain.RunStatus, reason message.Message, next *time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE orchestration_runs SET status = $2, reason = $3, reason_message = $5, next_action_at = $4, lease_until = NULL
		 WHERE id = $1
	`, runID, status, reason.Reason, next, reason)
	return err
}

func (w *Worker) prepareDeployment(ctx context.Context, run runLease) error {
	call, cancel := context.WithTimeout(ctx, w.timeout)
	sha, found, readErr := w.repository.LookupRef(call, run.repo, run.baseRef)
	cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now := w.now()
	if readErr != nil || !found || sha == "" {
		return w.store.deferRun(ctx, run, now, now.Add(w.retry), message.BaseLookupPending)
	}
	return w.store.runTransaction(ctx, run, now, func(tx pgx.Tx) error {
		var revision domain.Revision
		var baseRef, target string
		var waiting bool
		var archived, legacy, shared bool
		var queued bool
		var upstream *domain.UpstreamSnapshot
		err := tx.QueryRow(ctx, `
			SELECT l.revision, 'refs/heads/' || b.base_branch, t.target_environment,
			       t.upstream_wait <> '' OR t.observation_at IS NOT NULL OR t.state NOT IN ('empty', 'confirmed')
			       OR orchestration_physical_upstream_wait(t.board_id, upstream.target_environment) <> '',
			       l.archived_at IS NOT NULL,
			       EXISTS (SELECT 1 FROM orchestration_legacy_bindings legacy WHERE legacy.list_id = l.id),
			       ((b.dev_environment = t.target_environment)::int + (b.sit_environment = t.target_environment)::int +
			        (b.uat_environment = t.target_environment)::int) > 1,
			       EXISTS (SELECT 1 FROM rebuild_intents WHERE list_id = l.id),
			       `+upstreamJSON+`
			  FROM board_lists l
			  JOIN boards b ON b.id = l.board_id
			  JOIN orchestration_targets t ON t.board_id = b.id AND t.environment = $3
			  LEFT JOIN orchestration_targets upstream ON upstream.board_id = t.board_id AND upstream.environment = t.upstream
			  LEFT JOIN orchestration_versions v ON v.operation_id = t.upstream_operation_id
			 WHERE b.id = $1 AND l.id = $2 AND t.active_run_id = $4
		`, run.boardID, run.listID, run.env, run.id).Scan(&revision, &baseRef, &target, &waiting, &archived, &legacy, &shared, &queued, &upstream)
		if err != nil {
			return err
		}
		if archived || !legacy || queued || waiting || revision != run.snapshot.ListRevision || baseRef != run.baseRef || target != run.target ||
			sha != run.snapshot.BaseSHA || !sameUpstream(upstream, run.snapshot.Upstream) {
			if !archived && !queued && legacy {
				if err := store.QueueRebuild(ctx, tx, run.boardID, run.listID, now); err != nil {
					return err
				}
			}
			return stopRun(ctx, tx, run, domain.RunSuperseded, message.RunInputsChanged, &now)
		}
		return reserveDeployment(ctx, tx, run, now, shared)
	})
}

func sameUpstream(a, b *domain.UpstreamSnapshot) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func reserveDeployment(ctx context.Context, tx pgx.Tx, run runLease, now time.Time, shared bool) error {
	var operationID string
	if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&operationID); err != nil {
		return err
	}
	request := provider.DeploymentRequest{
		OperationID: operationID, RunID: run.id, CandidateRef: run.previewRef,
		CandidateSHA: run.candidate, Environment: run.env, TargetConfig: run.targetConfig,
	}
	if shared || run.targetConfig != nil {
		request.TargetEnvironment = run.target
	}
	if err := registerRunAttempt(ctx, tx, run.boardID, request, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE orchestration_environments SET state = 'deploying', observation_reason = ''
		 WHERE board_id = $1 AND environment = $2 AND active_run_id = $3
	`, run.boardID, run.env, run.id); err != nil {
		return err
	}
	return setRunStatus(ctx, tx, run.id, domain.RunDeploying, message.Message{}, &now)
}

func registerRunAttempt(ctx context.Context, tx pgx.Tx, boardID string, request provider.DeploymentRequest, now time.Time) error {
	if _, err := insertDispatch(ctx, tx, boardID, request, false); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO orchestration_deployments(operation_id, status, started_at) VALUES ($1,'pending',$2)`,
		request.OperationID, now)
	return err
}
