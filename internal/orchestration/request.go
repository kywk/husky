package orchestration

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"husky/internal/provider"
)

// Both the CI adapter and the runner use the logical environment on the durable
// request. The target name is pinned at registration for runner validation.
const environmentTarget = `CASE %s WHEN 'DEV' THEN b.dev_environment
	WHEN 'SIT' THEN b.sit_environment WHEN 'UAT' THEN b.uat_environment
	WHEN 'PROD' THEN COALESCE(NULLIF(to_jsonb(b)->>'production_environment', ''), 'PROD') ELSE %s END`

func insertDispatch(ctx context.Context, tx pgx.Tx, boardID string, req provider.DeploymentRequest) error {
	const env = "$6::text"
	target := fmt.Sprintf(environmentTarget, env, env)
	tag, err := tx.Exec(ctx, `
		INSERT INTO orchestration_dispatches(
		    operation_id, board_id, run_id, candidate_ref, candidate_sha, environment, artifact_id, target_environment
		)
		SELECT $1, b.id, r.id, $4, $5, $6, $7, `+target+`
		  FROM boards b JOIN orchestration_runs r ON r.board_id = b.id
		 WHERE b.id = $2 AND r.id = $3 AND r.candidate_sha = $5
	`, req.OperationID, boardID, req.RunID, req.CandidateRef, req.CandidateSHA, req.Environment, req.ArtifactID)
	if err == nil && tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}
