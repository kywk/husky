package orchestration

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"husky/internal/provider"
)

// The physical target is pinned at registration for runner validation.
const environmentTarget = `CASE %s WHEN 'DEV' THEN b.dev_environment
	WHEN 'SIT' THEN b.sit_environment WHEN 'UAT' THEN b.uat_environment
	WHEN 'PROD' THEN COALESCE(NULLIF(to_jsonb(b)->>'production_environment', ''), 'PROD') ELSE %s END`

func insertDispatch(ctx context.Context, tx pgx.Tx, boardID string, req provider.DeploymentRequest, publication bool) (string, error) {
	const env = "$6::text"
	target := fmt.Sprintf(environmentTarget, env, env)
	var registeredTarget string
	err := tx.QueryRow(ctx, `
		INSERT INTO orchestration_dispatches(
		    operation_id, board_id, run_id, candidate_ref, candidate_sha, environment, artifact_id,
		    target_environment, explicit_target, publication, target_config, intent
		)
		SELECT $1, b.id, r.id, $4, $5, $6, $7, COALESCE(NULLIF($8, ''), `+target+`), $8 <> '', $9, $10, $11
		  FROM boards b JOIN orchestration_runs r ON r.board_id = b.id
		 WHERE b.id = $2 AND r.id = $3 AND r.candidate_sha = $5
		   AND ($10::jsonb IS NULL OR ($10->>'environment' = $8 AND ($9 OR r.target_config = $10)))
		RETURNING target_environment
	`, req.OperationID, boardID, req.RunID, req.CandidateRef, req.CandidateSHA, req.Environment, req.ArtifactID,
		req.TargetEnvironment, publication, req.TargetConfig, req.Intent).Scan(&registeredTarget)
	return registeredTarget, err
}
