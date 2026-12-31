package orchestration

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/message"
)

var ErrTargetBusy = errors.New("physical deployment target is busy")

// reservePhysicalTarget is called under the board lock. The row survives lease
// expiry so a worker can resume while other runs wait for a terminal outcome.
func reservePhysicalTarget(ctx context.Context, tx pgx.Tx, boardID, target string, runID, operationID *string) error {
	if target == "" {
		return errors.New("deployment has no physical target")
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO orchestration_target_reservations(board_id, target_environment, run_id, operation_id)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (board_id, target_environment) DO UPDATE SET run_id = EXCLUDED.run_id
		WHERE orchestration_target_reservations.run_id IS NOT DISTINCT FROM EXCLUDED.run_id
		  AND orchestration_target_reservations.operation_id IS NOT DISTINCT FROM EXCLUDED.operation_id
	`, boardID, target, runID, operationID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrTargetBusy
	}
	return err
}

func releasePhysicalRun(ctx context.Context, tx pgx.Tx, run runLease) error {
	_, err := tx.Exec(ctx, `DELETE FROM orchestration_target_reservations WHERE board_id = $1 AND run_id = $2`, run.boardID, run.id)
	return err
}

func blockPhysicalTarget(ctx context.Context, tx pgx.Tx, run runLease) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO orchestration_target_blocks(board_id, target_environment, run_id) VALUES ($1,$2,$3)
		ON CONFLICT (board_id, target_environment) DO UPDATE SET run_id = EXCLUDED.run_id
	`, run.boardID, run.target, run.id)
	return err
}

// An initial dispatch must still inherit the same confirmed deployment.
// A retry keeps its pinned candidate.
func runDispatchUpstream(ctx context.Context, tx pgx.Tx, runID string) (wait message.Message, stale bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(orchestration_physical_upstream_message(r.board_id, upstream.target_environment), '{}'::jsonb),
		       r.candidate_run_id IS NULL AND (r.line_id IS NULL OR r.list_id IS NULL)
		       AND (SELECT count(*) FROM orchestration_dispatches a WHERE a.run_id = r.id AND NOT a.publication) <= 1
		       AND (r.snapshot->'upstream'->>'deploymentId' IS DISTINCT FROM v.deployment_id
		            OR r.snapshot->'upstream'->>'runId' IS DISTINCT FROM v.version->>'runId'
		            OR r.snapshot->'upstream'->>'sha' IS DISTINCT FROM v.version->>'sha')
		  FROM orchestration_runs r
		  CROSS JOIN LATERAL (SELECT orchestration_run_upstream(r) AS target_environment) upstream
		  LEFT JOIN orchestration_physical_versions v ON (v.board_id, v.target_environment) =
		       (r.board_id, upstream.target_environment)
		 WHERE r.id = $1
	`, runID).Scan(&wait, &stale)
	return wait, stale, err
}

func confirmPhysicalVersion(ctx context.Context, tx pgx.Tx, boardID, target, operationID string, skip domain.Environment, now time.Time) error {
	if _, err := tx.Exec(ctx, `
		DELETE FROM orchestration_target_blocks block USING orchestration_physical_versions v
		 WHERE block.board_id = $1 AND block.target_environment = $2
		   AND (v.board_id, v.target_environment, v.operation_id) = (block.board_id, block.target_environment, $3)
	`, boardID, target, operationID); err != nil {
		return err
	}
	if err := syncLegacyTarget(ctx, tx, boardID, target, operationID, skip, now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		WITH destinations AS (
		    SELECT a.line_id, a.stage_id, a.release_list_id FROM deployment_line_assignments a WHERE a.board_id = $1
		    UNION
		    SELECT r.line_id, r.stage_id, r.list_id FROM orchestration_runs r
		     WHERE r.board_id = $1 AND r.line_id IS NOT NULL AND r.candidate_run_id IS NULL
		    UNION
		    SELECT s.line_id, s.stage_id, NULL::uuid
		      FROM deployment_line_stages s JOIN boards b ON b.id = s.board_id
		      JOIN orchestration_line_target_names target ON (target.board_id, target.config_revision, target.target_id) =
		           (s.board_id, s.config_revision, s.target_id)
		     WHERE s.board_id = $1 AND s.kind = 'deploy' AND (s.line_id, s.stage_id) <> ('default', 'uat')
		       AND NOT target.release_target AND target.target_environment <> b.production_environment
		), dependents AS (
		    SELECT DISTINCT s.line_id, s.stage_id, d.release_list_id
		      FROM deployment_line_stages s JOIN destinations d USING (line_id, stage_id)
		      JOIN orchestration_line_target_names up ON (up.board_id, up.config_revision, up.target_id) =
		           (s.board_id, s.config_revision, s.upstream_target_id)
		     WHERE s.board_id = $1 AND s.kind = 'deploy' AND up.target_environment = $2
		       AND NOT EXISTS (SELECT 1 FROM orchestration_legacy_bindings legacy WHERE legacy.board_id = s.board_id
		                        AND legacy.line_id = s.line_id AND legacy.stage_id = s.stage_id
		                        AND legacy.release_list_id IS NOT DISTINCT FROM d.release_list_id)
		)
		SELECT queue_deployment_line_rebuild($1, d.line_id, d.stage_id, d.release_list_id, $4)
		  FROM dependents d WHERE EXISTS (SELECT 1 FROM orchestration_physical_versions v
		                                   WHERE v.board_id = $1 AND v.target_environment = $2 AND v.operation_id = $3)
	`, boardID, target, operationID, now)
	return err
}

// syncLegacyTarget projects a newly confirmed physical version onto legacy
// environments sharing that physical name and wakes their dependents.
func syncLegacyTarget(ctx context.Context, tx pgx.Tx, boardID, target, operationID string, skip domain.Environment, now time.Time) error {
	rows, err := tx.Query(ctx, `
		INSERT INTO orchestration_environments(board_id, environment, state, current_operation_id,
		    last_success_operation_id, observed_target, observation_at)
		SELECT b.id, mapping.environment, 'confirmed', v.operation_id, v.operation_id, mapping.target, NULL
		  FROM boards b CROSS JOIN LATERAL (VALUES
		      ('DEV', b.dev_environment), ('SIT', b.sit_environment), ('UAT', b.uat_environment)
		  ) mapping(environment, target)
		  JOIN orchestration_physical_versions v ON v.board_id = b.id AND v.target_environment = mapping.target
		 WHERE b.id = $1 AND mapping.target = $2 AND v.operation_id = $3 AND mapping.environment <> $4
		ON CONFLICT (board_id, environment) DO UPDATE SET state = 'confirmed',
		    current_operation_id = EXCLUDED.current_operation_id,
		    last_success_operation_id = EXCLUDED.last_success_operation_id,
		    blocking_run_id = NULL,
		    observed_target = EXCLUDED.observed_target, observation_at = NULL,
		    observation_lease_until = NULL, observation_reason = ''
		WHERE orchestration_environments.active_run_id IS NULL
		  AND orchestration_environments.current_operation_id IS DISTINCT FROM EXCLUDED.current_operation_id
		RETURNING environment
	`, boardID, target, operationID, skip)
	if err != nil {
		return err
	}
	environments, err := pgx.CollectRows(rows, pgx.RowTo[domain.Environment])
	if err != nil {
		return err
	}
	for _, env := range environments {
		if err := rebuildDownstream(ctx, tx, boardID, env, now); err != nil {
			return err
		}
	}
	return nil
}
