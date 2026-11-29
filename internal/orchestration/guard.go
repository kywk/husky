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
	return insertDispatch(ctx, tx, boardID, request)
}

// CloseDispatch prevents any future claim for an operation whose result is final.
func (s *Store) CloseDispatch(ctx context.Context, tx pgx.Tx, boardID, operationID string) error {
	if err := lockBoard(ctx, tx, boardID); err != nil {
		return err
	}
	return closeDispatch(ctx, tx, boardID, operationID, time.Now())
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
		var boardID string
		err := tx.QueryRow(ctx, `
			SELECT b.id::text FROM boards b `+repositoryJoins+`
			  JOIN orchestration_dispatches d ON d.board_id = b.id
			 WHERE d.operation_id = $1 AND instance.provider = $2 AND instance.id::text = $3 AND repo.project_id = $4
			 FOR UPDATE OF b
		`, request.OperationID, repo.Provider, repo.Instance, repo.ProjectID).Scan(&boardID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		const env = "d.environment"
		target := fmt.Sprintf(environmentTarget, env, env)
		tag, err := tx.Exec(ctx, `
			UPDATE orchestration_dispatches d SET dispatch_started_at = clock_timestamp()
			  FROM boards b
			 WHERE d.operation_id = $1 AND d.board_id = $2 AND b.id = d.board_id
			   AND d.run_id::text = $3 AND d.candidate_ref = $4 AND d.candidate_sha = $5
			   AND d.environment = $6 AND d.artifact_id = $7
			   AND d.dispatch_started_at IS NULL AND d.closed_at IS NULL
			   AND d.target_environment = `+target,
			request.OperationID, boardID, request.RunID, request.CandidateRef, request.CandidateSHA,
			request.Environment, request.ArtifactID)
		if err == nil {
			claimed = tag.RowsAffected() == 1
		}
		return err
	})
	return claimed, err
}

// ClaimedRequest returns the original request even after the attempt has closed.
// The CI adapter uses it to verify any matched pipeline and deployment evidence.
func (s *Store) ClaimedRequest(ctx context.Context, repo domain.RepositoryID, operationID string) (provider.DeploymentRequest, bool, error) {
	var request provider.DeploymentRequest
	err := s.pool.QueryRow(ctx, `
		SELECT d.operation_id, d.run_id::text, d.candidate_ref, d.candidate_sha, d.environment, d.artifact_id
		  FROM boards b `+repositoryJoins+` JOIN orchestration_dispatches d ON d.board_id = b.id
		 WHERE d.operation_id = $1 AND instance.provider = $2 AND instance.id::text = $3
		   AND repo.project_id = $4 AND d.dispatch_started_at IS NOT NULL
	`, operationID, repo.Provider, repo.Instance, repo.ProjectID).Scan(&request.OperationID, &request.RunID,
		&request.CandidateRef, &request.CandidateSHA, &request.Environment, &request.ArtifactID)
	if errors.Is(err, pgx.ErrNoRows) {
		return provider.DeploymentRequest{}, false, nil
	}
	return request, err == nil, err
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
