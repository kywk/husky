package webhooks

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
)

// The caller holds the board lock and records the terminal result in the same
// transaction. Only a newly recorded event fans out to the current subscribers.
const enqueue = `
	, identified AS MATERIALIZED (
	    SELECT gen_random_uuid() AS id, source.* FROM source
	    WHERE target_id IS NOT NULL AND target_environment <> ''
	), event AS (
	    INSERT INTO deployment_webhook_events
	        (id, board_id, target_id, target_environment, run_id, operation_id, type, occurred_at, payload)
	    SELECT id, board_id, target_id, target_environment, run_id, operation_id, type, occurred_at,
	           (jsonb_build_object('schemaVersion', 1, 'eventId', id, 'type', type, 'occurredAt',
	               to_char(occurred_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),
	               'workspaceId', workspace_id, 'boardId', board_id, 'targetId', target_id,
	               'targetEnvironment', target_environment, 'runId', run_id) || details)::json
	    FROM identified
	    ON CONFLICT DO NOTHING
	    RETURNING id, board_id, target_id, target_environment, type
	)
	INSERT INTO deployment_webhook_deliveries (event_id, endpoint_id, endpoint_revision)
	SELECT event.id, endpoint.id, endpoint.revision
	FROM event
	JOIN deployment_webhook_targets t USING (board_id, target_id, target_environment)
	JOIN deployment_webhook_endpoints endpoint USING (board_id, target_id)
	JOIN deployment_webhook_endpoint_versions version ON (version.endpoint_id, version.revision) = (endpoint.id, endpoint.revision)
	WHERE endpoint.deleted_at IS NULL AND version.enabled AND event.type = ANY(version.events)
`

// RecordMergeFailure emits the first persisted conflict for a blocked run.
func RecordMergeFailure(ctx context.Context, tx pgx.Tx, runID string, at time.Time) error {
	_, err := tx.Exec(ctx, `
		WITH source AS (
		    SELECT r.board_id, b.workspace_id, r.id AS run_id, r.target_environment,
		           COALESCE(r.target_id, legacy.target_id) AS target_id, 'merge_failed'::text AS type,
		           NULL::text AS operation_id, $2::timestamptz AS occurred_at,
		           jsonb_strip_nulls(jsonb_build_object('stepOrdinal', conflict.ordinal, 'cardId', conflict.card_id)) AS details
		    FROM orchestration_runs r JOIN boards b ON b.id = r.board_id
		    LEFT JOIN orchestration_line_target_names legacy
		      ON r.target_id IS NULL AND (legacy.board_id, legacy.config_revision, legacy.target_environment) =
		         (r.board_id, COALESCE(r.config_revision, 1), r.target_environment)
		    JOIN LATERAL (
		        SELECT ordinal, card_id FROM orchestration_merge_steps
		        WHERE run_id = r.id AND status = 'conflict' ORDER BY ordinal LIMIT 1
		    ) conflict ON true
		    WHERE r.id = $1 AND r.status = 'blocked'
		)`+enqueue, runID, at)
	return err
}

// RecordDeployment emits a confirmed attempt result. A configured publication
// supplies the production target from the approval, since its run is the UAT run.
func RecordDeployment(ctx context.Context, tx pgx.Tx, attempt domain.DeploymentAttempt, productionTargetID string) error {
	var eventType string
	switch attempt.Status {
	case domain.DeploymentSucceeded:
		eventType = "deploy_succeeded"
	case domain.DeploymentCIFailed, domain.DeploymentFailed:
		eventType = "deploy_failed"
	default:
		return nil
	}
	var pipelineID string
	if attempt.Pipeline != nil {
		pipelineID = attempt.Pipeline.ID
	}
	_, err := tx.Exec(ctx, `
		WITH source AS (
		    SELECT d.board_id, b.workspace_id, r.id AS run_id, d.target_environment,
		           CASE WHEN d.publication THEN COALESCE(NULLIF($2, ''), production.target_id)
		                ELSE COALESCE(r.target_id, legacy.target_id) END AS target_id,
		           d.operation_id, $3::text AS type, COALESCE($4::timestamptz, clock_timestamp()) AS occurred_at,
		           CASE WHEN d.intent = '' THEN '{}'::jsonb ELSE jsonb_build_object('intent', d.intent) END ||
		           CASE WHEN $3 = 'deploy_succeeded' THEN jsonb_build_object('operationId', d.operation_id,
		                'candidateSha', d.candidate_sha, 'pipelineId', $5::text, 'deploymentId', $6::text)
		                ELSE jsonb_build_object('operationId', d.operation_id, 'status', $7::text) END AS details
		    FROM orchestration_dispatches d
		    JOIN orchestration_runs r ON (r.board_id, r.id) = (d.board_id, d.run_id)
		    JOIN boards b ON b.id = d.board_id
		    LEFT JOIN orchestration_line_target_names legacy ON NOT d.publication AND r.target_id IS NULL
		      AND (legacy.board_id, legacy.config_revision, legacy.target_environment) =
		          (d.board_id, COALESCE(r.config_revision, 1), d.target_environment)
		    LEFT JOIN deployment_webhook_targets production ON d.publication AND $2 = ''
		      AND (production.board_id, production.target_environment) = (d.board_id, d.target_environment)
		    WHERE d.operation_id = $1 AND d.closed_at IS NOT NULL
		      AND (d.publication OR d.dispatch_started_at IS NOT NULL)
		)`+enqueue, attempt.OperationID, productionTargetID, eventType, attempt.FinishedAt, pipelineID, attempt.DeploymentID, attempt.Status)
	return err
}
