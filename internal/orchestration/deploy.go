package orchestration

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/store"
	"husky/internal/webhooks"
)

type attempt struct {
	request      provider.DeploymentRequest
	target       string
	status       domain.DeploymentStatus
	pipeline     domain.Pipeline
	deploymentID string
	dispatched   bool
}

func (s *Store) activeAttempt(ctx context.Context, run runLease) (attempt, error) {
	var a attempt
	err := s.pool.QueryRow(ctx, `
		SELECT request.operation_id, request.run_id::text, request.candidate_ref, request.candidate_sha,
		       request.environment, request.artifact_id, request.target_environment, d.status, d.pipeline_id,
		       d.pipeline_url, d.deployment_id, request.dispatch_started_at IS NOT NULL,
		       CASE WHEN request.explicit_target THEN request.target_environment ELSE '' END, request.target_config
		  FROM orchestration_dispatches request JOIN orchestration_deployments d USING (operation_id)
		 WHERE request.board_id = $1 AND request.run_id = $2 AND request.environment = $3 AND NOT request.publication
		 ORDER BY d.attempt_order DESC LIMIT 1
	`, run.boardID, run.id, run.env).Scan(&a.request.OperationID, &a.request.RunID, &a.request.CandidateRef,
		&a.request.CandidateSHA, &a.request.Environment, &a.request.ArtifactID, &a.target,
		&a.status, &a.pipeline.ID, &a.pipeline.URL, &a.deploymentID, &a.dispatched, &a.request.TargetEnvironment, &a.request.TargetConfig)
	return a, err
}

func (w *Worker) deploy(ctx context.Context, run runLease) error {
	a, err := w.store.activeAttempt(ctx, run)
	if err != nil {
		return err
	}
	call, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()

	if a.status == domain.DeploymentCIFailed || a.status == domain.DeploymentFailed {
		evidence, err := w.ci.ObserveEnvironment(call, run.repo, run.env)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		now := w.now()
		return w.store.reconcileFailure(ctx, run, a, evidence, err, now, now.Add(w.retry))
	}
	report, found, lookupErr := w.ci.LookupDeployment(call, run.repo, a.request.OperationID)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if lookupErr != nil {
		var rejection provider.DispatchRejection
		if errors.As(lookupErr, &rejection) && rejection.Valid() && a.dispatched && a.pipeline.ID == "" && a.deploymentID == "" {
			now := w.now()
			return w.store.saveAttempt(ctx, run, a, domain.DeploymentCIFailed, a.pipeline, "", nil, rejection.Error(), now, now)
		}
		return w.saveUnknown(ctx, run, a, "等待核對 CI 與部署結果")
	}
	if !found {
		if a.dispatched {
			return w.saveUnknown(ctx, run, a, "等待查得已領取的部署")
		}
		now := w.now()
		handled, err := w.store.checkRunDispatch(ctx, run, a, now, now.Add(w.retry))
		if err != nil || handled {
			return err
		}
		pipeline, startErr := w.ci.StartDeployment(call, run.repo, a.request)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if startErr != nil || pipeline.ID == "" {
			return w.saveUnknown(ctx, run, a, "等待核對 CI 啟動結果")
		}
		now = w.now()
		return w.store.saveAttempt(ctx, run, a, domain.DeploymentDeploying, pipeline, "", nil, "", now, now.Add(w.retry))
	}

	pipeline, ok := mergePipeline(a.pipeline, report.Pipeline)
	if !a.dispatched || report.OperationID != a.request.OperationID || !ok ||
		(a.deploymentID != "" && report.DeploymentID != "" && a.deploymentID != report.DeploymentID) {
		return w.saveUnknown(ctx, run, a, "外部操作識別與已保存的部署不符")
	}
	deploymentID := report.DeploymentID
	if deploymentID == "" {
		deploymentID = a.deploymentID
	}
	now := w.now()
	next := now.Add(w.retry)
	switch report.Status {
	case domain.DeploymentSucceeded:
		evidence := report.Evidence
		if !validSuccess(a.request, evidence, pipeline, deploymentID) {
			return w.saveUnknown(ctx, run, a, "部署證據與候選 SHA、產物或環境不符")
		}
		pipeline, _ = mergePipeline(pipeline, &evidence.Pipeline)
		verified := *evidence
		verified.Pipeline = pipeline
		verified.DeployedAt = dbTime(verified.DeployedAt)
		return w.store.saveAttempt(ctx, run, a, report.Status, pipeline, verified.DeploymentID, &verified, "", now, now)
	case domain.DeploymentCIFailed:
		return w.store.saveAttempt(ctx, run, a, report.Status, pipeline, deploymentID, nil, "CI 執行失敗", now, now)
	case domain.DeploymentFailed:
		return w.store.saveAttempt(ctx, run, a, report.Status, pipeline, deploymentID, nil, "部署執行失敗", now, now)
	case domain.DeploymentPending, domain.DeploymentDeploying:
		return w.store.saveAttempt(ctx, run, a, domain.DeploymentDeploying, pipeline, deploymentID, nil, "", now, next)
	default:
		return w.store.saveAttempt(ctx, run, a, domain.DeploymentUnknown, pipeline, deploymentID, nil,
			"等待核對部署結果", now, next)
	}
}

func (s *Store) checkRunDispatch(ctx context.Context, run runLease, a attempt, now, retry time.Time) (bool, error) {
	handled := true
	err := s.runTransaction(ctx, run, now, func(tx pgx.Tx) error {
		var claimed bool
		if err := tx.QueryRow(ctx, `
			SELECT dispatch_started_at IS NOT NULL FROM orchestration_dispatches
			WHERE board_id = $1 AND operation_id = $2 AND NOT publication
		`, run.boardID, a.request.OperationID).Scan(&claimed); err != nil {
			return err
		}
		if claimed || a.pipeline.ID != "" || a.deploymentID != "" {
			return setRunStatus(ctx, tx, run.id, domain.RunAwaitingReconciliation, "等待核對已領取的部署", &retry)
		}
		production, err := isReleaseTarget(ctx, tx, run.boardID, a.target)
		if err != nil {
			return err
		}
		if production {
			return closeUnstartedRun(ctx, tx, run, a, now, domain.RunBlocked, "正式部署目標須經發版核准")
		}
		if run.lineID == "" {
			var target string
			if err := tx.QueryRow(ctx, `SELECT target_environment FROM orchestration_targets WHERE board_id = $1 AND environment = $2`,
				run.boardID, run.env).Scan(&target); err != nil {
				return err
			}
			if target != a.target {
				if err := requeueAfterUpstreamChange(ctx, tx, run, now); err != nil {
					return err
				}
				return closeUnstartedRun(ctx, tx, run, a, now, domain.RunSuperseded, "GitLab 環境映射已變更")
			}
		}
		reason, stale, err := runDispatchUpstream(ctx, tx, run.id)
		if err != nil {
			return err
		}
		if reason != "" {
			return setRunStatus(ctx, tx, run.id, run.status, reason, &retry)
		}
		if stale {
			if err := requeueAfterUpstreamChange(ctx, tx, run, now); err != nil {
				return err
			}
			return closeUnstartedRun(ctx, tx, run, a, now, domain.RunSuperseded, "組版的上游已變更")
		}
		handled = false
		return nil
	})
	return handled, err
}

func requeueAfterUpstreamChange(ctx context.Context, tx pgx.Tx, run runLease, now time.Time) error {
	if run.lineID != "" {
		return requeueLine(ctx, tx, run, now)
	}
	var legacy bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orchestration_legacy_bindings WHERE board_id = $1 AND list_id = $2)`,
		run.boardID, run.listID).Scan(&legacy); err != nil || !legacy {
		return err
	}
	return store.QueueRebuild(ctx, tx, run.boardID, run.listID, now)
}

func closeUnstartedRun(ctx context.Context, tx pgx.Tx, run runLease, a attempt, now time.Time, status domain.RunStatus, reason string) error {
	if err := closeDispatch(ctx, tx, run.boardID, a.request.OperationID, now); err != nil {
		return err
	}
	if err := writeAttempt(ctx, tx, a.request.OperationID, domain.DeploymentCIFailed, a.pipeline, "", nil, reason, &now); err != nil {
		return err
	}
	var next *time.Time
	if run.lineID == "" {
		// Registration put the logical environment into deploying. No CI
		// request was issued, so its last confirmed observation still applies.
		if _, err := tx.Exec(ctx, `
			UPDATE orchestration_environments
			   SET state = CASE WHEN observed_target <> $4 THEN 'unknown'
			                    WHEN current_operation_id IS NULL THEN 'empty' ELSE 'confirmed' END,
			       observation_reason = ''
			 WHERE board_id = $1 AND environment = $2 AND active_run_id = $3
		`, run.boardID, run.env, run.id, a.target); err != nil {
			return err
		}
		if status == domain.RunSuperseded {
			next = &now
		}
	}
	return stopRun(ctx, tx, run, status, reason, next)
}

func mergePipeline(current domain.Pipeline, report *domain.Pipeline) (domain.Pipeline, bool) {
	if report == nil || report.ID == "" {
		return current, true
	}
	if current.ID != "" && current.ID != report.ID {
		return current, false
	}
	current.ID = report.ID
	if report.URL != "" {
		current.URL = report.URL
	}
	return current, true
}

func validSuccess(req provider.DeploymentRequest, e *domain.DeploymentEvidence, pipeline domain.Pipeline, deploymentID string) bool {
	return e != nil && e.Environment == req.Environment && e.SHA == req.CandidateSHA &&
		e.ArtifactID != "" && (req.ArtifactID == "" || e.ArtifactID == req.ArtifactID) &&
		e.DeploymentID != "" && (deploymentID == "" || deploymentID == e.DeploymentID) &&
		e.Pipeline.ID != "" && (pipeline.ID == "" || pipeline.ID == e.Pipeline.ID) && !e.DeployedAt.IsZero()
}

func (w *Worker) saveUnknown(ctx context.Context, run runLease, a attempt, reason string) error {
	now := w.now()
	return w.store.saveAttempt(ctx, run, a, domain.DeploymentUnknown, a.pipeline, a.deploymentID,
		nil, reason, now, now.Add(w.retry))
}

func (s *Store) saveAttempt(ctx context.Context, run runLease, a attempt, status domain.DeploymentStatus,
	pipeline domain.Pipeline, deploymentID string, evidence *domain.DeploymentEvidence, reason string, now, next time.Time) error {
	return s.runTransaction(ctx, run, now, func(tx pgx.Tx) error {
		if run.lineID != "" {
			return saveLineAttempt(ctx, tx, run, a, status, pipeline, deploymentID, evidence, reason, now, next)
		}
		var target string
		if err := tx.QueryRow(ctx, `
			SELECT target_environment FROM orchestration_targets WHERE board_id = $1 AND environment = $2 AND active_run_id = $3
		`, run.boardID, run.env, run.id).Scan(&target); err != nil {
			return err
		}
		if status == domain.DeploymentSucceeded && target != a.target && a.request.TargetConfig == nil {
			status, evidence, reason = domain.DeploymentUnknown, nil, "環境映射已變更，等待核對部署目標"
			next = now.Add(time.Second)
		}
		var finished *time.Time
		runStatus := domain.RunAwaitingReconciliation
		envState := domain.EnvironmentUnknown
		switch status {
		case domain.DeploymentSucceeded:
			finished, runStatus, envState = &now, domain.RunRefSyncPending, domain.EnvironmentConfirmed
		case domain.DeploymentDeploying:
			runStatus, envState = domain.RunDeploying, domain.EnvironmentDeploying
		case domain.DeploymentCIFailed, domain.DeploymentFailed:
			finished = &now
		}
		if finished != nil {
			if err := closeDispatch(ctx, tx, run.boardID, a.request.OperationID, now); err != nil {
				return err
			}
		}
		if err := writeAttempt(ctx, tx, a.request.OperationID, status, pipeline, deploymentID, evidence, reason, finished); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE orchestration_environments
			   SET state = CASE WHEN state = 'unknown' AND $3 = 'deploying' THEN 'unknown' ELSE $3 END,
			       current_operation_id = CASE WHEN $3 = 'confirmed' THEN $4 ELSE current_operation_id END,
			       last_success_operation_id = CASE WHEN $3 = 'confirmed' THEN $4 ELSE last_success_operation_id END,
			       observed_target = CASE WHEN $3 = 'confirmed' THEN $6 ELSE observed_target END,
			       observation_reason = CASE WHEN state = 'unknown' AND $3 = 'deploying' THEN observation_reason ELSE $5 END
			 WHERE board_id = $1 AND environment = $2
		`, run.boardID, run.env, envState, a.request.OperationID, reason, a.target)
		if err != nil {
			return err
		}
		return setRunStatus(ctx, tx, run.id, runStatus, reason, &next)
	})
}

func writeAttempt(ctx context.Context, tx pgx.Tx, operationID string, status domain.DeploymentStatus,
	pipeline domain.Pipeline, deploymentID string, evidence *domain.DeploymentEvidence, reason string, finished *time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE orchestration_deployments SET status = $2, pipeline_id = $3, pipeline_url = $4,
		       deployment_id = $5, evidence = $6, reason = $7, finished_at = $8 WHERE operation_id = $1
	`, operationID, status, pipeline.ID, pipeline.URL, deploymentID, evidence, reason, finished)
	if err != nil || finished == nil {
		return err
	}
	return webhooks.RecordDeployment(ctx, tx, domain.DeploymentAttempt{
		OperationID: operationID, Status: status, Pipeline: &pipeline, DeploymentID: deploymentID, FinishedAt: finished,
	}, "")
}

func (s *Store) reconcileFailure(ctx context.Context, run runLease, a attempt, evidence *domain.DeploymentEvidence,
	observeErr error, now, retry time.Time) error {
	return s.runTransaction(ctx, run, now, func(tx pgx.Tx) error {
		var target string
		err := tx.QueryRow(ctx, `
			SELECT target_environment
			  FROM orchestration_targets WHERE board_id = $1 AND environment = $2 AND active_run_id = $3
		`, run.boardID, run.env, run.id).Scan(&target)
		if err != nil {
			return err
		}
		result, err := resolveObservation(ctx, tx, run.boardID, run.env, target, evidence, observeErr)
		if err != nil {
			return err
		}
		if result.state == domain.EnvironmentUnknown {
			_, err = tx.Exec(ctx, `
				UPDATE orchestration_runs SET next_action_at = $2, lease_until = NULL, reason = $3 WHERE id = $1
			`, run.id, retry, result.reason)
			return err
		}
		if err := recordPhysicalObservation(ctx, tx, run.boardID, target, result, now, "legacy"); err != nil {
			return err
		}
		if target != a.target && a.status == domain.DeploymentFailed {
			if err := observeLegacyAliases(ctx, tx, run.boardID, a.target, now); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `
			UPDATE orchestration_environments
			   SET state = $3, current_operation_id = $4, observed_target = $5, observation_at = NULL, observation_reason = ''
			 WHERE board_id = $1 AND environment = $2
		`, run.boardID, run.env, result.state, result.current, target)
		if err != nil {
			return err
		}
		reason := "部署執行失敗"
		if a.status == domain.DeploymentCIFailed {
			reason = "CI 執行失敗"
		}
		if target != a.target {
			return stopRun(ctx, tx, run, domain.RunSuperseded, "GitLab 環境映射已變更", &now)
		}
		return stopRun(ctx, tx, run, domain.RunFailed, reason, &now)
	})
}
