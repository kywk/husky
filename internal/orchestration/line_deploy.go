package orchestration

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/message"
	"husky/internal/provider"
)

func (w *Worker) prepareLineDeployment(ctx context.Context, run runLease) error {
	call, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	var baseSHA string
	var found bool
	var err error
	if !run.fromCandidate && !run.priorAttempt {
		baseSHA, found, err = w.repository.LookupRef(call, run.repo, run.baseRef)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || !found || baseSHA == "" {
			now := w.now()
			return w.store.deferRun(ctx, run, now, now.Add(w.retry), message.BaseLookupPending)
		}
	}
	head, found, err := w.repository.LookupRef(call, run.repo, run.previewRef)
	if err == nil && !found {
		err = w.git.CompareAndSwapRef(call, run.repo, provider.RefUpdate{Ref: run.previewRef, NewSHA: run.candidate})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now := w.now()
	if err != nil || (found && head != run.candidate) {
		return w.store.stopBuild(ctx, run, now, domain.RunFailed, message.CandidateRefUnverified)
	}
	return w.store.runTransaction(ctx, run, now, func(tx pgx.Tx) error {
		production, err := isReleaseTarget(ctx, tx, run.boardID, run.target)
		if err != nil {
			return err
		}
		if production {
			return stopRun(ctx, tx, run, domain.RunBlocked, message.ReleaseApprovalNeeded, nil)
		}
		if !run.fromCandidate && !run.priorAttempt {
			stale, err := lineRunStale(ctx, tx, run, baseSHA)
			if err != nil {
				return err
			}
			if stale {
				if err := requeueLine(ctx, tx, run, now); err != nil {
					return err
				}
				return stopRun(ctx, tx, run, domain.RunSuperseded, message.RunInputsChanged, nil)
			}
		}
		wait, _, err := runDispatchUpstream(ctx, tx, run.id)
		if err != nil {
			return err
		}
		if wait.Reason != "" {
			next := now.Add(w.retry)
			return setRunStatus(ctx, tx, run.id, run.status, wait, &next)
		}
		var operationID string
		if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&operationID); err != nil {
			return err
		}
		request := provider.DeploymentRequest{
			OperationID: operationID, RunID: run.id, CandidateRef: run.previewRef, CandidateSHA: run.candidate,
			Environment: run.env, TargetEnvironment: run.target, ArtifactID: run.artifact, TargetConfig: run.targetConfig,
		}
		if err := registerRunAttempt(ctx, tx, run.boardID, request, now); err != nil {
			return err
		}
		return setRunStatus(ctx, tx, run.id, domain.RunDeploying, message.Message{}, &now)
	})
}

func isReleaseTarget(ctx context.Context, tx pgx.Tx, boardID, target string) (bool, error) {
	var release bool
	err := tx.QueryRow(ctx, `
		SELECT b.production_environment = $2 OR EXISTS (
			SELECT 1 FROM orchestration_line_target_names t
			WHERE t.board_id = b.id AND t.config_revision = b.lines_config_revision AND t.target_environment = $2 AND t.release_target
		) FROM boards b WHERE b.id = $1
	`, boardID, target).Scan(&release)
	return release, err
}

func lineRunStale(ctx context.Context, tx pgx.Tx, run runLease, baseSHA string) (bool, error) {
	var stale bool
	var upstream string
	err := tx.QueryRow(ctx, `
		SELECT 'refs/heads/' || b.base_branch <> $4 OR s.stage_id IS NULL OR target.target_environment IS DISTINCT FROM $6
		       OR l.archived_at IS NOT NULL OR (l.id IS NOT NULL AND l.revision <> $7)
		       OR EXISTS (SELECT 1 FROM deployment_line_rebuild_intents i
				            WHERE i.board_id = b.id AND i.line_id = $2 AND i.stage_id = $3
				              AND i.release_list_id IS NOT DISTINCT FROM NULLIF($5, '')::uuid),
		       COALESCE(up.target_environment, '')
		  FROM boards b
		  LEFT JOIN deployment_line_stages s ON s.board_id = b.id AND s.line_id = $2 AND s.stage_id = $3 AND s.kind = 'deploy'
		  LEFT JOIN orchestration_line_target_names target ON (target.board_id, target.config_revision, target.target_id)
		                         = (s.board_id, s.config_revision, s.target_id)
		  LEFT JOIN orchestration_line_target_names up ON (up.board_id, up.config_revision, up.target_id)
		                         = (s.board_id, s.config_revision, s.upstream_target_id) AND $5 = ''
		  LEFT JOIN board_lists l ON l.id = NULLIF($5, '')::uuid AND l.board_id = b.id
		 WHERE b.id = $1
	`, run.boardID, run.lineID, run.stageID, run.baseRef, run.listID, run.target, run.snapshot.ListRevision).Scan(&stale, &upstream)
	if err != nil || stale || baseSHA != run.snapshot.BaseSHA {
		return true, err
	}
	current, err := currentLineUpstream(ctx, tx, run.boardID, upstream)
	return !sameUpstream(current, run.snapshot.Upstream), err
}

func requeueLine(ctx context.Context, tx pgx.Tx, run runLease, now time.Time) error {
	_, err := tx.Exec(ctx, `SELECT queue_deployment_line_rebuild($1, $2, $3, NULLIF($4, '')::uuid, $5)
		WHERE NOT EXISTS (SELECT 1 FROM deployment_line_rebuild_intents i WHERE i.board_id = $1 AND i.line_id = $2 AND i.stage_id = $3
		                  AND i.release_list_id IS NOT DISTINCT FROM NULLIF($4, '')::uuid)`,
		run.boardID, run.lineID, run.stageID, run.listID, now)
	return err
}

func saveLineAttempt(ctx context.Context, tx pgx.Tx, run runLease, a attempt, status domain.DeploymentStatus,
	pipeline domain.Pipeline, deploymentID string, evidence *domain.DeploymentEvidence, reason message.Message, now, next time.Time) error {
	if a.target != run.target {
		status, evidence, reason = domain.DeploymentUnknown, nil, message.TargetMismatch
	}
	var finished *time.Time
	runStatus := domain.RunAwaitingReconciliation
	switch status {
	case domain.DeploymentSucceeded:
		finished, runStatus = &now, domain.RunRefSyncPending
	case domain.DeploymentCIFailed, domain.DeploymentFailed:
		finished, runStatus = &now, domain.RunFailed
	case domain.DeploymentDeploying:
		runStatus = domain.RunDeploying
	}
	if finished != nil {
		if err := closeDispatch(ctx, tx, run.boardID, a.request.OperationID, now); err != nil {
			return err
		}
	}
	if err := writeAttempt(ctx, tx, a.request.OperationID, status, pipeline, deploymentID, evidence, reason, finished); err != nil {
		return err
	}
	if finished == nil {
		return setRunStatus(ctx, tx, run.id, runStatus, reason, &next)
	}
	if evidence != nil {
		if _, err := tx.Exec(ctx, `UPDATE orchestration_runs SET artifact_id = $2 WHERE id = $1`, run.id, evidence.ArtifactID); err != nil {
			return err
		}
		return setRunStatus(ctx, tx, run.id, runStatus, message.Message{}, &now)
	}
	if status == domain.DeploymentFailed {
		if err := observeLegacyAliases(ctx, tx, run.boardID, run.target, now); err != nil {
			return err
		}
	}
	if err := blockPhysicalTarget(ctx, tx, run); err != nil {
		return err
	}
	return stopRun(ctx, tx, run, runStatus, reason, nil)
}

func observeLegacyAliases(ctx context.Context, tx pgx.Tx, boardID, target string, now time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE orchestration_environments e SET state = 'unknown', observation_at = $3,
		       observation_reason = $4, observation_message = $5
		  FROM orchestration_targets t WHERE e.board_id = $1 AND t.board_id = e.board_id
		   AND e.environment = t.environment AND t.target_environment = $2 AND e.active_run_id IS NULL
	`, boardID, target, now, message.ObservationPending.Reason, message.ObservationPending)
	return err
}
