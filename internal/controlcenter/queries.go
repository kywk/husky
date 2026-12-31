package controlcenter

import (
	"context"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/message"
	"husky/internal/orchestration"
)

const boardsSQL = `
	SELECT b.id::text, b.name, i.provider, i.id::text, r.project_id, r.project_path,
	       config.topology, b.dev_environment, b.sit_environment, b.uat_environment, b.production_environment
	  FROM boards b JOIN deployment_line_configs config
	    ON (config.board_id, config.revision) = (b.id, b.lines_config_revision)
	  JOIN repositories r ON r.id = b.repository_id
	  JOIN provider_instances i ON i.id = r.instance_id
	 WHERE b.workspace_id = $1 AND b.id = ANY($2::text[]::uuid[])
	 ORDER BY b.name, b.id
`

func readBoards(ctx context.Context, db orchestration.Queryer, workspace string, ids []string) ([]boardTopology, error) {
	rows, err := db.Query(ctx, boardsSQL, workspace, ids)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]boardTopology{}, rows, func(row pgx.CollectableRow) (boardTopology, error) {
		var board boardTopology
		err := row.Scan(&board.BoardID, &board.Name, &board.Repository.Provider, &board.Repository.Instance,
			&board.Repository.ProjectID, &board.Repository.Path, &board.DeploymentTopology,
			&board.DEV, &board.SIT, &board.UAT, &board.PROD)
		return board, err
	})
}

const targetsSQL = `
	WITH failures AS MATERIALIZED (
	    SELECT DISTINCT ON (a.board_id, a.target_environment, a.publication)
	           a.board_id, a.target_environment, a.publication, a.run_id, a.operation_id, a.status, a.activity_at, a.reason, a.reason_message, a.attempt_order
	      FROM control_center_deployment_attempts a
	     WHERE a.board_id = ANY($1::text[]::uuid[]) AND a.status IN ('ci_failed','deployment_failed')
	     ORDER BY a.board_id, a.target_environment, a.publication, a.activity_at DESC, a.attempt_order DESC, a.operation_id DESC
	)
	SELECT t.board_id::text, t.target_id, t.target_environment,
	       CASE
	           WHEN active.status IN ('unknown','deployment_failed') THEN 'unknown'
	           WHEN active.status IN ('pending','deploying') THEN 'deploying'
	           WHEN current.operation_id IS NOT NULL THEN 'confirmed'
	           WHEN o.state = 'empty' THEN 'empty'
	           ELSE 'unknown' END,
	       CASE WHEN active.status IS NULL OR active.status NOT IN ('unknown','deployment_failed')
	            THEN current.version END,
	       latest.version,
	       CASE WHEN failure.operation_id IS NOT NULL THEN jsonb_build_object(
	            'runId', failure.run_id, 'operationId', failure.operation_id, 'status', failure.status,
	            'at', failure.activity_at, 'reason', NULLIF(failure.reason, ''))
	            || CASE WHEN failure.reason <> '' THEN failure.reason_message ELSE '{}'::jsonb END END,
	       COALESCE(run.line_id, 'default'),
	       CASE WHEN current.publication THEN COALESCE(batch.release_stage_id, 'release')
	            ELSE COALESCE(run.stage_id, lower(run.environment), '') END,
	       latest.version IS NULL AND current.operation_id IS NULL AND EXISTS (
	           SELECT 1 FROM orchestration_dispatches a JOIN orchestration_deployments d USING (operation_id)
	            WHERE (a.board_id, a.target_environment) = (t.board_id, t.target_environment)
	              AND (NOT t.production OR a.publication) AND d.status = 'succeeded')
	  FROM control_center_configured_targets t
	  LEFT JOIN control_center_target_observations o USING (board_id, target_environment)
	  -- LATERAL 讓每個目標走主鍵索引；直接 join view 時規劃器低估列數，會重複掃描全部部署紀錄。
	  LEFT JOIN LATERAL (
	      SELECT v.operation_id, v.run_id, v.publication, v.version FROM control_center_verified_deployments v
	       WHERE (v.board_id, v.target_environment, v.operation_id) =
	             (o.board_id, o.target_environment, o.current_operation_id)
	       LIMIT 1
	  ) current ON NOT t.production OR current.publication
	  LEFT JOIN orchestration_runs run ON run.id = current.run_id AND run.board_id = t.board_id
	  LEFT JOIN deployment_line_release_batches batch ON (batch.board_id, batch.list_id) = (run.board_id, run.list_id)
	  LEFT JOIN orchestration_target_reservations p ON (p.board_id, p.target_environment) = (t.board_id, t.target_environment)
	  LEFT JOIN LATERAL (
	      SELECT a.status FROM control_center_deployment_attempts a
	       WHERE (a.board_id, a.target_environment) = (t.board_id, t.target_environment)
	         AND (a.operation_id = p.operation_id OR (a.run_id = p.run_id AND NOT a.publication))
	       ORDER BY a.attempt_order DESC LIMIT 1
	  ) active ON true
	  LEFT JOIN LATERAL (
	      SELECT s.operation_id FROM control_center_latest_successes s
	       WHERE (s.board_id, s.target_environment) = (t.board_id, t.target_environment)
	         AND (NOT t.production OR s.publication)
	       ORDER BY s.deployed_at DESC, s.attempt_order DESC, s.operation_id DESC LIMIT 1
	  ) success ON true
	  LEFT JOIN LATERAL (
	      SELECT v.version FROM control_center_verified_deployments v WHERE v.operation_id = success.operation_id LIMIT 1
	  ) latest ON true
	  LEFT JOIN LATERAL (
	      SELECT a.run_id, a.operation_id, a.status, a.activity_at, a.reason, a.reason_message
	        FROM failures a
	       WHERE (a.board_id, a.target_environment) = (t.board_id, t.target_environment)
	         AND (NOT t.production OR a.publication)
	       ORDER BY a.activity_at DESC, a.attempt_order DESC, a.operation_id DESC LIMIT 1
	  ) failure ON true
	 WHERE t.board_id = ANY($1::text[]::uuid[])
`

func readTargets(ctx context.Context, db orchestration.Queryer, ids []string, boards []boardTopology) (map[targetScope]*deploymentTarget, error) {
	rows, err := db.Query(ctx, targetsSQL, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	targets := make(map[targetScope]*deploymentTarget)
	for rows.Next() {
		var key targetScope
		var target deploymentTarget
		if err := rows.Scan(&key.boardID, &key.targetID, &target.Target.Environment, &target.State,
			&target.Current, &target.LastSuccessful, &target.LatestFailure, &target.lineID, &target.stageID, &target.unattributed); err != nil {
			return nil, err
		}
		target.Target.TargetID = key.targetID
		for _, version := range []*Version{target.Current, target.LastSuccessful} {
			if version != nil {
				version.DeployedAt = version.DeployedAt.UTC()
			}
		}
		if target.LatestFailure != nil {
			target.LatestFailure.At = target.LatestFailure.At.UTC()
		}
		targets[key] = &target
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, board := range boards {
		columns := board.targetColumns()
		for _, definition := range board.Targets {
			key := targetScope{board.BoardID, definition.ID}
			if targets[key] == nil && definition.Environment == "" {
				targets[key] = &deploymentTarget{Target: Target{TargetID: definition.ID, State: domain.EnvironmentUnknown}}
			}
			if target := targets[key]; target != nil {
				target.Name, target.Column = definition.Name, columns[definition.ID]
				target.stages = board.targetStages(definition.ID)
			}
		}
		if target := targets[targetScope{board.BoardID, legacyProduction}]; target != nil {
			target.Name, target.NameCode = message.ProductionEnvironment.Reason, message.ProductionEnvironment.ReasonCode
			target.Column = columns[legacyProduction]
			target.stages = board.targetStages(legacyProduction)
		}
	}
	return targets, nil
}

// Each current operation contributes its original candidate and the exact
// verified upstream operations pinned by that candidate, regardless of today's config.
const lineageSQL = `
	WITH RECURSIVE lineage AS (
	    SELECT v.operation_id AS root, v.board_id, v.run_id, v.candidate_id, v.sha, v.artifact_id,
	           ARRAY[v.run_id] AS path
	      FROM control_center_verified_deployments v WHERE v.operation_id = ANY($1::text[])
	    UNION ALL
	    SELECT l.root, v.board_id, v.run_id, v.candidate_id, v.sha, v.artifact_id, l.path || v.run_id
	      FROM lineage l
	      JOIN orchestration_runs c ON (c.board_id, c.id) = (l.board_id, l.candidate_id)
	      JOIN LATERAL (
	          SELECT min(u.operation_id) AS operation_id FROM control_center_verified_deployments u
	           WHERE u.board_id = l.board_id AND u.deployment_id = c.snapshot#>>'{upstream,deploymentId}'
	             AND u.run_id::text = c.snapshot#>>'{upstream,runId}' AND u.sha = c.snapshot#>>'{upstream,sha}'
	           HAVING count(*) = 1
	      ) upstream ON true
	      JOIN control_center_verified_deployments v ON v.operation_id = upstream.operation_id
	     WHERE NOT v.run_id = ANY(l.path)
	)
	SELECT l.root, l.run_id::text, l.sha, c.snapshot,
	       COALESCE(c.candidate_sha = l.sha AND c.candidate_run_id IS NULL AND
	         (l.run_id = l.candidate_id OR EXISTS (
	            SELECT 1 FROM control_center_verified_deployments source
	             WHERE source.board_id = l.board_id AND source.run_id = l.candidate_id
	               AND source.sha = l.sha AND source.artifact_id = l.artifact_id AND NOT source.publication
	         )), false),
	       COALESCE(steps.items, '[]'::jsonb), COALESCE(steps.active_keys, '{}'::jsonb)
	  FROM lineage l
	  LEFT JOIN orchestration_runs c ON (c.board_id, c.id) = (l.board_id, l.candidate_id)
	  LEFT JOIN LATERAL (
	      SELECT jsonb_agg(jsonb_build_object('kind', m.kind, 'cardId', m.card_id, 'inputSha', m.input_sha, 'status', m.status)
	                      ORDER BY m.ordinal) AS items,
	             jsonb_object_agg(card.id::text, card.ticket_key)
	                 FILTER (WHERE card.id IS NOT NULL AND card.archived_at IS NULL) AS active_keys
	        FROM orchestration_merge_steps m LEFT JOIN cards card ON card.id = m.card_id
	       WHERE m.run_id = c.id AND (card.id IS NULL OR card.board_id = c.board_id)
	  ) steps ON true
	 ORDER BY l.root, cardinality(l.path)
`

const branchesSQL = `
	WITH unrecorded AS (
	    -- 已核對成功的部署已收進 control_center_branch_history，這裡只展開其餘可能改動過環境的派送。
	    SELECT a.board_id, a.run_id, a.target_environment
	      FROM orchestration_deployments d JOIN orchestration_dispatches a USING (operation_id)
	     WHERE a.board_id = ANY($1::text[]::uuid[]) AND NOT d.history_recorded AND d.status <> 'ci_failed'
	       AND (d.status = 'succeeded' OR a.dispatch_started_at IS NOT NULL)
	    UNION
	    SELECT a.board_id, a.run_id, a.target_environment
	      FROM release_publish_jobs j
	     CROSS JOIN LATERAL jsonb_array_elements(j.deployments) item
	      JOIN orchestration_dispatches a ON a.board_id = j.board_id AND a.operation_id = item->>'operationId'
	       AND a.publication AND a.run_id::text = j.run_id
	      LEFT JOIN orchestration_deployments d USING (operation_id)
	     WHERE j.board_id = ANY($1::text[]::uuid[]) AND a.dispatch_started_at IS NOT NULL
	       AND item->>'status' IN ('pending','deploying','unknown','deployment_failed')
	       AND d.history_recorded IS NOT TRUE
	), historical_cards AS (
	    SELECT board_id, card_id, ticket_key, branch_ref, true AS succeeded, target_environment
	      FROM control_center_branch_history WHERE board_id = ANY($1::text[]::uuid[])
	    UNION ALL
	    SELECT DISTINCT p.board_id, b.card_id, b.ticket_key, b.branch_ref, false, p.target_environment
	      FROM unrecorded p
	      JOIN orchestration_runs r ON (r.board_id, r.id) = (p.board_id, p.run_id)
	      JOIN control_center_candidate_branches b
	        ON (b.board_id, b.candidate_id) = (p.board_id, COALESCE(r.candidate_run_id, r.id))
	), sources AS (
	    SELECT c.board_id, c.id::text AS card_id, c.ticket_key, c.branch_ref,
	           true AS active, false AS archived, NULL::text AS deployed, NULL::text AS possible
	      FROM cards c JOIN board_lists l ON (l.board_id, l.id) = (c.board_id, c.list_id)
	     WHERE c.board_id = ANY($1::text[]::uuid[]) AND c.archived_at IS NULL AND l.archived_at IS NULL
	       AND c.ticket_key <> ''
	    UNION ALL
	    SELECT a.board_id, COALESCE(c.id::text, ''), a.ticket_key, a.branch_ref,
	           false, true, NULL, NULL
	      FROM release_archive_ticket_cards a
	      JOIN release_archives archive ON (archive.board_id, archive.id) = (a.board_id, a.archive_id)
	      LEFT JOIN cards c ON c.board_id = a.board_id AND c.branch_ref = a.branch_ref
	         AND c.id::text = archive.snapshot->'cards'->((a.position - 1)::int)->>'cardId'
	     WHERE a.board_id = ANY($1::text[]::uuid[]) AND a.ticket_key <> '' AND a.branch_ref <> ''
	    UNION ALL
	    SELECT p.board_id, p.card_id::text, resolved.ticket_key, p.branch_ref,
	           false, false,
	           CASE WHEN p.succeeded THEN p.target_environment END, CASE WHEN NOT p.succeeded THEN p.target_environment END
	      FROM historical_cards p
	      LEFT JOIN cards source ON source.id = p.card_id
	     CROSS JOIN LATERAL (SELECT CASE WHEN source.id IS NOT NULL AND source.archived_at IS NULL
	          THEN source.ticket_key ELSE p.ticket_key END AS ticket_key) resolved
	     WHERE (source.id IS NULL OR source.board_id = p.board_id) AND resolved.ticket_key <> ''
	)
	SELECT board_id::text, card_id, ticket_key, branch_ref, bool_or(active), bool_or(archived),
	       array_agg(DISTINCT deployed) FILTER (WHERE deployed IS NOT NULL),
	       array_agg(DISTINCT possible) FILTER (WHERE possible IS NOT NULL)
	  FROM sources GROUP BY board_id, card_id, ticket_key, branch_ref
`

type branchIdentity struct {
	cardID, ticketKey, branchRef string
}

type branchRecord struct {
	boardID string
	branchIdentity
	active, archived   bool
	deployed, possible []string
}

func readBranches(ctx context.Context, db orchestration.Queryer, ids []string) ([]branchRecord, error) {
	rows, err := db.Query(ctx, branchesSQL, ids)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]branchRecord{}, rows, func(row pgx.CollectableRow) (branchRecord, error) {
		var branch branchRecord
		err := row.Scan(&branch.boardID, &branch.cardID, &branch.ticketKey, &branch.branchRef,
			&branch.active, &branch.archived, &branch.deployed, &branch.possible)
		return branch, err
	})
}

const warningsSQL = `
	WITH latest AS (
	    -- 由衝突的組版反查是否已有更新的一輪。舊版清單與部署線階段各走自己的索引。
	    SELECT r.* FROM orchestration_runs r
	     WHERE r.board_id = ANY($1::text[]::uuid[]) AND r.candidate_run_id IS NULL AND r.status = 'blocked'
	       AND NOT EXISTS (
	           SELECT 1 FROM orchestration_runs newer
	            WHERE r.line_id IS NULL AND newer.line_id IS NULL AND newer.candidate_run_id IS NULL
	              AND (newer.board_id, newer.list_id) = (r.board_id, r.list_id)
	              AND (newer.created_at, newer.id) > (r.created_at, r.id))
	       AND NOT EXISTS (
	           SELECT 1 FROM orchestration_runs newer
	            WHERE newer.candidate_run_id IS NULL
	              AND (newer.board_id, newer.line_id, newer.stage_id) = (r.board_id, r.line_id, r.stage_id)
	              AND newer.list_id IS NOT DISTINCT FROM r.list_id
	              AND (newer.created_at, newer.id) > (r.created_at, r.id))
	)
	SELECT r.board_id::text, c.id::text, c.branch_ref,
	       COALESCE(c.ticket_key, ''), r.id::text, m.ordinal,
	       target.target_id, a.line_id, a.stage_id
	  FROM latest r
	  JOIN orchestration_merge_steps m ON m.run_id = r.id AND m.kind = 'card' AND m.status = 'conflict'
	  JOIN cards c ON (c.board_id, c.id, c.sha) = (r.board_id, m.card_id, m.input_sha)
	  LEFT JOIN orchestration_legacy_bindings binding
	    ON r.line_id IS NULL AND (binding.board_id, binding.list_id) = (r.board_id, r.list_id)
	  LEFT JOIN board_lists l ON (l.board_id, l.id) = (binding.board_id, binding.list_id)
	  JOIN deployment_line_assignments a ON (a.board_id, a.card_id) = (c.board_id, c.id)
	   AND (a.line_id, a.stage_id) = (COALESCE(r.line_id, binding.line_id), COALESCE(r.stage_id, binding.stage_id))
	   AND a.release_list_id IS NOT DISTINCT FROM CASE WHEN r.line_id IS NULL THEN binding.release_list_id ELSE r.list_id END
	  JOIN deployment_line_stages stage ON (stage.board_id, stage.line_id, stage.stage_id) = (a.board_id, a.line_id, a.stage_id)
	  JOIN control_center_configured_targets target ON (target.board_id, target.target_id) = (a.board_id, stage.target_id)
	   AND (target.target_id, target.target_environment) = (COALESCE(r.target_id, binding.target_id), r.target_environment)
	 WHERE c.archived_at IS NULL AND c.branch_present
	   AND (r.line_id IS NOT NULL OR r.snapshot->>'listRevision' = l.revision::text)
	   AND EXISTS (
	       SELECT 1 FROM jsonb_array_elements(
	           CASE WHEN jsonb_typeof(r.snapshot->'cards') = 'array' THEN r.snapshot->'cards' ELSE '[]'::jsonb END
	       ) card
	       WHERE card->>'cardId' = c.id::text AND card->>'branchRef' = c.branch_ref AND card->>'sha' = c.sha
	   )
	 ORDER BY r.board_id, r.created_at DESC, r.id, m.ordinal
`

func readWarnings(ctx context.Context, db orchestration.Queryer, ids []string) ([]Warning, error) {
	rows, err := db.Query(ctx, warningsSQL, ids)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]Warning{}, rows, func(row pgx.CollectableRow) (Warning, error) {
		warning := Warning{Kind: "merge_conflict"}
		err := row.Scan(&warning.BoardID, &warning.CardID, &warning.BranchRef, &warning.TicketKey,
			&warning.RunID, &warning.StepOrdinal, &warning.TargetID, &warning.LineID, &warning.StageID)
		return warning, err
	})
}
