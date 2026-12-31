package orchestration

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
)

// RegisterDispatch stores the immutable request in the caller's release transaction.
func (s *Store) RegisterDispatch(ctx context.Context, tx pgx.Tx, boardID string, request provider.DeploymentRequest) error {
	if err := lockBoard(ctx, tx, boardID); err != nil {
		return err
	}
	target, err := insertDispatch(ctx, tx, boardID, request, true)
	if err != nil {
		return err
	}
	return reservePhysicalTarget(ctx, tx, boardID, target, nil, &request.OperationID)
}

// CloseDispatch prevents any future claim for an operation whose result is final.
func (s *Store) CloseDispatch(ctx context.Context, tx pgx.Tx, boardID, operationID string) error {
	if err := lockBoard(ctx, tx, boardID); err != nil {
		return err
	}
	if err := closeDispatch(ctx, tx, boardID, operationID, time.Now()); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM orchestration_target_reservations WHERE board_id = $1 AND operation_id = $2`, boardID, operationID)
	return err
}

// RecordPublicationEvidence adds verified release evidence to the physical target history.
// The release worker calls this in the same board transaction that closes the dispatch.
func (s *Store) RecordPublicationEvidence(ctx context.Context, tx pgx.Tx, boardID string, attempt domain.DeploymentAttempt) error {
	evidence := attempt.Evidence
	if attempt.Status != domain.DeploymentSucceeded || evidence == nil {
		return errors.New("publication has no verified deployment evidence")
	}
	var target string
	err := tx.QueryRow(ctx, `SELECT target_environment FROM orchestration_dispatches
		WHERE board_id = $1 AND operation_id = $2 AND publication AND closed_at IS NOT NULL
		  AND candidate_sha = $3 AND artifact_id = $4 AND environment = $5`, boardID, attempt.OperationID,
		evidence.SHA, evidence.ArtifactID, evidence.Environment).Scan(&target)
	if err != nil {
		return err
	}
	verified := *evidence
	verified.DeployedAt = dbTime(verified.DeployedAt)
	if _, err := tx.Exec(ctx, `
		INSERT INTO orchestration_deployments(operation_id, status, started_at, finished_at, pipeline_id, pipeline_url, deployment_id, evidence)
		VALUES ($1, 'succeeded', $2, $3, $4, $5, $6, $7)
		ON CONFLICT (operation_id) DO UPDATE SET status = 'succeeded', finished_at = EXCLUDED.finished_at,
		    pipeline_id = EXCLUDED.pipeline_id, pipeline_url = EXCLUDED.pipeline_url,
		    deployment_id = EXCLUDED.deployment_id, evidence = EXCLUDED.evidence, reason = ''
	`, attempt.OperationID, attempt.StartedAt, verified.DeployedAt, verified.Pipeline.ID,
		verified.Pipeline.URL, verified.DeploymentID, verified); err != nil {
		return err
	}
	return confirmPhysicalVersion(ctx, tx, boardID, target, attempt.OperationID, "", time.Now())
}

// RecordPublicationAttempt keeps an unfinished or failed publication attempt in
// the deployment ledger, so failures stay visible without the release job.
func (s *Store) RecordPublicationAttempt(ctx context.Context, tx pgx.Tx, boardID string, attempt domain.DeploymentAttempt) error {
	var pipeline domain.Pipeline
	if attempt.Pipeline != nil {
		pipeline = *attempt.Pipeline
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO orchestration_deployments(operation_id, status, started_at, finished_at, pipeline_id, pipeline_url,
		    deployment_id, reason, reason_message)
		SELECT d.operation_id, $3, $4, $5, $6, $7, $8, $9, $10 FROM orchestration_dispatches d
		 WHERE d.board_id = $1 AND d.operation_id = $2 AND d.publication
		ON CONFLICT (operation_id) DO UPDATE SET status = EXCLUDED.status, finished_at = EXCLUDED.finished_at,
		    pipeline_id = EXCLUDED.pipeline_id, pipeline_url = EXCLUDED.pipeline_url,
		    deployment_id = EXCLUDED.deployment_id, reason = EXCLUDED.reason,
		    reason_message = EXCLUDED.reason_message
	`, boardID, attempt.OperationID, attempt.Status, attempt.StartedAt, attempt.FinishedAt, pipeline.ID, pipeline.URL,
		attempt.DeploymentID, attempt.Reason, attempt.Message)
	if err == nil && tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}

func closeDispatch(ctx context.Context, tx pgx.Tx, boardID, operationID string, now time.Time) error {
	tag, err := tx.Exec(ctx, `
		UPDATE orchestration_dispatches SET closed_at = COALESCE(closed_at, $3)
		 WHERE board_id = $1 AND operation_id = $2
	`, boardID, operationID, now)
	if err == nil && tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}

// ClaimDispatch validates the entire request before granting a single caller
// permission to issue the external CI request. The claim survives every restart.
func (s *Store) ClaimDispatch(ctx context.Context, repo domain.RepositoryID, request provider.DeploymentRequest) (bool, error) {
	var claimed bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var boardID, runID string
		var publication bool
		err := tx.QueryRow(ctx, `
			SELECT b.id::text, d.run_id::text, d.publication FROM boards b `+repositoryJoins+`
			  JOIN orchestration_dispatches d ON d.board_id = b.id
			 WHERE d.operation_id = $1 AND instance.provider = $2 AND instance.id::text = $3 AND repo.project_id = $4
			 FOR UPDATE OF b
		`, request.OperationID, repo.Provider, repo.Instance, repo.ProjectID).Scan(&boardID, &runID, &publication)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !publication {
			wait, stale, err := runDispatchUpstream(ctx, tx, runID)
			if err != nil || wait.Reason != "" || stale {
				return err
			}
		}
		const env = "d.environment"
		target := fmt.Sprintf(environmentTarget, env, env)
		tag, err := tx.Exec(ctx, `
			UPDATE orchestration_dispatches d SET dispatch_started_at = clock_timestamp()
			  FROM boards b JOIN orchestration_runs r ON r.board_id = b.id
			 WHERE d.operation_id = $1 AND d.board_id = $2 AND b.id = d.board_id
			   AND r.id = d.run_id
			   AND d.run_id::text = $3 AND d.candidate_ref = $4 AND d.candidate_sha = $5
			   AND d.environment = $6 AND d.artifact_id = $7
			   AND d.target_config IS NOT DISTINCT FROM $9::jsonb AND d.intent = $10
			   AND d.dispatch_started_at IS NULL AND d.closed_at IS NULL
			   AND ((d.explicit_target AND d.target_environment = $8 AND (r.line_id IS NOT NULL OR d.publication OR d.target_environment = `+target+`))
			     OR (NOT d.explicit_target AND $8 = '' AND d.target_environment = `+target+`))
			   AND (d.publication OR (d.target_environment <> b.production_environment AND NOT EXISTS (
			       SELECT 1 FROM orchestration_line_target_names t WHERE t.board_id = d.board_id
			        AND t.config_revision = b.lines_config_revision AND t.target_environment = d.target_environment AND t.release_target
			   )))
			   AND EXISTS (SELECT 1 FROM orchestration_target_reservations p
			                WHERE p.board_id = d.board_id AND p.target_environment = d.target_environment
			                  AND (p.operation_id = d.operation_id OR (NOT d.publication AND p.run_id = d.run_id)))`,
			request.OperationID, boardID, request.RunID, request.CandidateRef, request.CandidateSHA,
			request.Environment, request.ArtifactID, request.TargetEnvironment, request.TargetConfig, request.Intent)
		if err == nil {
			claimed = tag.RowsAffected() == 1
		}
		return err
	})
	return claimed, err
}

// ClaimedDispatch returns the immutable request and any rejection, including after closure.
func (s *Store) ClaimedDispatch(ctx context.Context, repo domain.RepositoryID, operationID string) (provider.DispatchClaim, bool, error) {
	var claim provider.DispatchClaim
	request := &claim.Request
	err := s.pool.QueryRow(ctx, `
		SELECT d.operation_id, d.run_id::text, d.candidate_ref, d.candidate_sha, d.environment, d.artifact_id,
		       CASE WHEN d.explicit_target THEN d.target_environment ELSE '' END, COALESCE(d.rejection_code, ''), d.target_config, d.intent
		  FROM boards b `+repositoryJoins+` JOIN orchestration_dispatches d ON d.board_id = b.id
		 WHERE d.operation_id = $1 AND instance.provider = $2 AND instance.id::text = $3
		   AND repo.project_id = $4 AND d.dispatch_started_at IS NOT NULL
	`, operationID, repo.Provider, repo.Instance, repo.ProjectID).Scan(&request.OperationID, &request.RunID,
		&request.CandidateRef, &request.CandidateSHA, &request.Environment, &request.ArtifactID, &request.TargetEnvironment,
		&claim.Rejection, &request.TargetConfig, &request.Intent)
	if errors.Is(err, pgx.ErrNoRows) {
		return provider.DispatchClaim{}, false, nil
	}
	return claim, err == nil, err
}

// RecordDispatchRejection writes only to the open claim for this repository and operation.
func (s *Store) RecordDispatchRejection(ctx context.Context, repo domain.RepositoryID, operationID string, rejection provider.DispatchRejection) (bool, error) {
	if !rejection.Valid() {
		return false, errors.New("invalid CI dispatch rejection code")
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE orchestration_dispatches d SET rejection_code = $5
		  FROM boards b `+repositoryJoins+`
		 WHERE d.board_id = b.id AND d.operation_id = $1
		   AND instance.provider = $2 AND instance.id::text = $3 AND repo.project_id = $4
		   AND d.dispatch_started_at IS NOT NULL AND d.closed_at IS NULL AND d.rejection_code IS NULL
	`, operationID, repo.Provider, repo.Instance, repo.ProjectID, rejection)
	return tag.RowsAffected() == 1, err
}

// WakePipeline is called within the durable inbox transaction. An early or
// unknown pipeline is picked up by periodic lookup after its operation is known.
func (s *Store) WakePipeline(ctx context.Context, tx pgx.Tx, repo domain.RepositoryID, pipelineID string) error {
	if pipelineID == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `
		UPDATE orchestration_runs r SET next_action_at = LEAST(r.next_action_at, clock_timestamp())
		  FROM orchestration_deployments d JOIN orchestration_dispatches request USING (operation_id)
		  JOIN boards b ON b.id = request.board_id `+repositoryJoins+`
		 WHERE r.id = request.run_id AND r.status IN ('deploying', 'awaiting_reconciliation')
		   AND d.pipeline_id = $1 AND instance.provider = $2 AND instance.id::text = $3 AND repo.project_id = $4
	`, pipelineID, repo.Provider, repo.Instance, repo.ProjectID)
	return err
}
