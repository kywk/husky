package orchestration

import (
	"context"
	"time"

	"husky/internal/domain"
)

type LineRunFilter struct {
	LineID        string
	StageID       string
	TargetID      string
	ReleaseListID string
	CardID        string
}

func (q *Queries) ListLineRuns(ctx context.Context, boardID string, filter LineRunFilter) ([]domain.Run, error) {
	board, err := uuid(boardID)
	if err != nil {
		return nil, err
	}
	return q.collectRuns(ctx, runProjection+`
		WHERE r.board_id = $1 AND ($2 = '' OR COALESCE(r.line_id, 'default') = $2)
		  AND ($3 = '' OR COALESCE(r.stage_id, lower(r.environment)) = $3)
		  AND ($4 = '' OR r.target_id = $4 OR (r.line_id IS NULL AND EXISTS (
		      SELECT 1 FROM orchestration_line_target_names t WHERE t.board_id = r.board_id AND t.target_id = $4
		       AND t.config_revision = COALESCE(r.config_revision, 1) AND t.target_environment = r.target_environment)))
		  AND ($5 = '' OR r.list_id::text = lower($5))
		  AND ($6 = '' OR EXISTS (SELECT 1 FROM orchestration_merge_steps m WHERE m.run_id = r.id AND m.card_id::text = lower($6)))
		ORDER BY r.created_at DESC, r.id DESC
	`, board, filter.LineID, filter.StageID, filter.TargetID, filter.ReleaseListID, filter.CardID)
}

type TargetVersion struct {
	RunID       string `json:"runId"`
	CandidateID string `json:"candidateId"`
	LineID      string `json:"lineId"`
	StageID     string `json:"stageId"`
	ListID      string `json:"listId,omitempty"`
	ReleaseKey  string `json:"releaseKey,omitempty"`
	domain.DeploymentEvidence
}

type TargetRun struct {
	RunID        string           `json:"runId,omitempty"`
	LineID       string           `json:"lineId"`
	StageID      string           `json:"stageId"`
	ListID       string           `json:"listId,omitempty"`
	Status       domain.RunStatus `json:"status"`
	CandidateSHA string           `json:"candidateSha,omitempty"`
	Reason       string           `json:"reason,omitempty"`
	ReadyAt      *time.Time       `json:"readyAt,omitempty"`
	Pipeline     *domain.Pipeline `json:"pipeline,omitempty"`
}

type TargetRuntime struct {
	TargetID          string                  `json:"targetId"`
	TargetEnvironment string                  `json:"targetEnvironment"`
	State             domain.EnvironmentState `json:"state"`
	Current           *TargetVersion          `json:"current,omitempty"`
	Active            *TargetRun              `json:"active,omitempty"`
	Latest            *TargetRun              `json:"latest,omitempty"`
	Queue             []TargetRun             `json:"queue"`
}

func (q *Queries) TargetRuntime(ctx context.Context, boardID, targetID string) (TargetRuntime, error) {
	board, err := uuid(boardID)
	if err != nil {
		return TargetRuntime{}, err
	}
	var target TargetRuntime
	err = q.db.QueryRow(ctx, `
		SELECT t.target_id, t.target_environment, CASE
		       WHEN active.status = 'awaiting_reconciliation' THEN 'unknown'
		       WHEN active.run IS NOT NULL THEN 'deploying'
		       WHEN unverified.result OR EXISTS (
		           SELECT 1 FROM orchestration_targets legacy
		           WHERE legacy.board_id=b.id AND legacy.target_environment=t.target_environment
		             AND legacy.state='unknown') THEN 'unknown'
		       WHEN current.version IS NOT NULL THEN 'confirmed' ELSE 'empty' END,
		       current.version, active.run, latest.run, COALESCE(queue.items, '[]'::jsonb)
		  FROM boards b JOIN orchestration_line_target_names t ON t.board_id = b.id AND t.config_revision = b.lines_config_revision
		  LEFT JOIN orchestration_physical_versions current ON current.board_id = b.id AND current.target_environment = t.target_environment
		  LEFT JOIN orchestration_deployments current_attempt ON current_attempt.operation_id = current.operation_id
		  LEFT JOIN LATERAL (
		      SELECT EXISTS (
		          SELECT 1 FROM orchestration_dispatches d JOIN orchestration_deployments result USING (operation_id)
		          JOIN orchestration_runs r ON r.id=d.run_id AND r.board_id=d.board_id
		          WHERE d.board_id=b.id AND d.target_environment=t.target_environment AND r.line_id IS NOT NULL
		            AND result.status='deployment_failed' AND result.attempt_order > COALESCE(current_attempt.attempt_order,0)
		      ) AS result
		  ) unverified ON true
		  LEFT JOIN orchestration_target_reservations p ON p.board_id = b.id AND p.target_environment = t.target_environment
		  LEFT JOIN orchestration_dispatches publish ON publish.operation_id = p.operation_id
		  LEFT JOIN LATERAL (
		      SELECT CASE WHEN p.operation_id IS NOT NULL THEN 'deploying' ELSE r.status END AS status,
		             jsonb_build_object('runId', r.id, 'listId', r.list_id, 'lineId', COALESCE(r.line_id, 'default'),
		                 'stageId', CASE WHEN p.operation_id IS NOT NULL THEN COALESCE(batch.release_stage_id, 'release')
		                                 ELSE COALESCE(r.stage_id, lower(r.environment)) END,
		                 'status', CASE WHEN p.operation_id IS NOT NULL THEN 'deploying' ELSE r.status END,
		                 'candidateSha', r.candidate_sha, 'reason', r.reason,
		                 'pipeline', CASE WHEN attempt.pipeline_id <> '' THEN
		                     jsonb_build_object('id', attempt.pipeline_id, 'url', attempt.pipeline_url) END) AS run
		        FROM orchestration_runs r
		        LEFT JOIN deployment_line_release_batches batch ON (batch.board_id, batch.list_id) = (r.board_id, r.list_id)
		        LEFT JOIN LATERAL (SELECT d.pipeline_id, d.pipeline_url, d.started_at FROM orchestration_dispatches a
		            JOIN orchestration_deployments d USING (operation_id)
		            WHERE a.run_id = r.id AND a.closed_at IS NULL AND a.target_environment = t.target_environment
	            ORDER BY d.attempt_order DESC LIMIT 1) attempt ON true
		       WHERE r.id = COALESCE(p.run_id, publish.run_id)
		  ) active ON true
		  LEFT JOIN LATERAL (
	      SELECT jsonb_build_object('runId', r.id, 'lineId', COALESCE(r.line_id, 'default'),
		                 'stageId', COALESCE(r.stage_id, lower(r.environment)), 'listId', r.list_id,
		                 'status', r.status, 'candidateSha', r.candidate_sha, 'reason', r.reason,
		                 'pipeline', CASE WHEN attempt.pipeline_id <> '' THEN
		                     jsonb_build_object('id', attempt.pipeline_id, 'url', attempt.pipeline_url) END) AS run
		        FROM orchestration_runs r
		        LEFT JOIN LATERAL (SELECT d.pipeline_id, d.pipeline_url, d.started_at FROM orchestration_dispatches a
		            JOIN orchestration_deployments d USING (operation_id)
		            WHERE a.board_id=r.board_id AND a.run_id=r.id AND NOT a.publication AND a.target_environment=t.target_environment
		            ORDER BY d.attempt_order DESC LIMIT 1) attempt ON true
		       WHERE r.board_id = b.id AND r.target_environment = t.target_environment
		       ORDER BY GREATEST(attempt.started_at, r.queued_at, r.created_at) DESC, r.id DESC LIMIT 1
		  ) latest ON true
		  LEFT JOIN LATERAL (
		      SELECT jsonb_agg(jsonb_build_object('runId', CASE WHEN w.kind = 'run' THEN w.work_id END,
		          'lineId', w.line_id, 'stageId', w.stage_id, 'listId', w.list_id, 'status', 'queued', 'readyAt', w.ready_at,
		          'reason', w.reason)
		          ORDER BY w.queue_position) AS items
		        FROM orchestration_physical_queue w WHERE w.board_id = b.id AND w.target_environment = t.target_environment
		  ) queue ON true
		 WHERE b.id = $1 AND t.target_id = $2
	`, board, targetID).Scan(&target.TargetID, &target.TargetEnvironment, &target.State,
		&target.Current, &target.Active, &target.Latest, &target.Queue)
	if err == nil && target.Queue == nil {
		target.Queue = []TargetRun{}
	}
	return target, err
}
