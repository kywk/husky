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
	WHEN 'QAS' THEN b.qas_environment WHEN 'REG' THEN b.reg_environment ELSE %s END`

func insertDispatch(ctx context.Context, tx pgx.Tx, boardID string, req provider.DeploymentRequest) error {
	const env = "$6::text"
	target := fmt.Sprintf(environmentTarget, env, env)
	_, err := tx.Exec(ctx, `
		INSERT INTO orchestration_dispatches(
		    operation_id, board_id, run_id, candidate_ref, candidate_sha, environment, artifact_id, target_environment
		)
		SELECT $1, b.id, $3, $4, $5, $6, $7, `+target+` FROM boards b WHERE b.id = $2
	`, req.OperationID, boardID, req.RunID, req.CandidateRef, req.CandidateSHA, req.Environment, req.ArtifactID)
	return err
}
