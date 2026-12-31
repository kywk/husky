package orchestration

import (
	"context"
	"time"

	"husky/internal/domain"
	"husky/internal/message"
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
	ArchiveID   string `json:"archiveId,omitempty"`
	domain.DeploymentEvidence
}

type TargetRun struct {
	RunID        string           `json:"runId,omitempty"`
	LineID       string           `json:"lineId"`
	StageID      string           `json:"stageId"`
	ListID       string           `json:"listId,omitempty"`
	Status       domain.RunStatus `json:"status"`
	CandidateSHA string           `json:"candidateSha,omitempty"`
	message.Message
	ReadyAt  *time.Time       `json:"readyAt,omitempty"`
	Pipeline *domain.Pipeline `json:"pipeline,omitempty"`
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

const targetState = `CASE
	WHEN p.operation_id IS NULL AND active_run.status = 'awaiting_reconciliation' THEN 'unknown'
	WHEN active_run.id IS NOT NULL THEN 'deploying'
	WHEN orchestration_target_unverified(b.id, t.target_environment) OR EXISTS (
	    SELECT 1 FROM orchestration_targets legacy
	    WHERE legacy.board_id=b.id AND legacy.target_environment=t.target_environment
	      AND legacy.state='unknown') THEN 'unknown'
	WHEN current.version IS NOT NULL THEN 'confirmed' ELSE 'empty' END`

const targetStateJoins = `
	LEFT JOIN orchestration_physical_versions current ON current.board_id = b.id AND current.target_environment = t.target_environment
	LEFT JOIN orchestration_target_reservations p ON p.board_id = b.id AND p.target_environment = t.target_environment
	LEFT JOIN orchestration_dispatches publish ON publish.operation_id = p.operation_id
	LEFT JOIN orchestration_runs active_run ON active_run.id = COALESCE(p.run_id, publish.run_id)
`

func (q *Queries) TargetRuntime(ctx context.Context, boardID, targetID string) (TargetRuntime, error) {
	board, err := uuid(boardID)
	if err != nil {
		return TargetRuntime{}, err
	}
	var target TargetRuntime
	err = q.db.QueryRow(ctx, `
		SELECT t.target_id, t.target_environment, `+targetState+`,
		       CASE WHEN archive.id IS NOT NULL THEN current.version || jsonb_build_object('archiveId', archive.id)
		            ELSE current.version END,
		       CASE WHEN active_run.id IS NOT NULL THEN
		           jsonb_build_object('runId', active_run.id, 'listId', active_run.list_id, 'lineId', COALESCE(active_run.line_id, 'default'),
		                 'stageId', CASE WHEN p.operation_id IS NOT NULL THEN COALESCE(batch.release_stage_id, 'release')
		                                 ELSE COALESCE(active_run.stage_id, lower(active_run.environment)) END,
		                 'status', CASE WHEN p.operation_id IS NOT NULL THEN 'deploying' ELSE active_run.status END,
		                 'candidateSha', active_run.candidate_sha,
		                 'pipeline', CASE WHEN active_attempt.pipeline_id <> '' THEN
		                     jsonb_build_object('id', active_attempt.pipeline_id, 'url', active_attempt.pipeline_url) END) || reason_fields(active_run.reason, active_run.reason_message) END,
		       latest.run, COALESCE(queue.items, '[]'::jsonb)
		  FROM boards b JOIN orchestration_line_target_names t ON t.board_id = b.id AND t.config_revision = b.lines_config_revision
		  `+targetStateJoins+`
		  LEFT JOIN orchestration_dispatches published ON published.operation_id = current.operation_id AND published.publication
		  LEFT JOIN release_archives archive ON (archive.board_id, archive.list_id) =
		    (published.board_id, NULLIF(current.version->>'listId', '')::uuid)
		    AND (archive.snapshot->'productionDeployment'->>'deploymentId' = current.deployment_id
		      OR archive.id = (SELECT archive_id FROM release_rollbacks WHERE operation_id = current.operation_id))
		  LEFT JOIN deployment_line_release_batches batch ON (batch.board_id, batch.list_id) = (active_run.board_id, active_run.list_id)
		  LEFT JOIN LATERAL (
		      SELECT d.pipeline_id, d.pipeline_url FROM orchestration_dispatches a
		      JOIN orchestration_deployments d USING (operation_id)
		      WHERE a.run_id = active_run.id AND a.closed_at IS NULL AND a.target_environment = t.target_environment
		      ORDER BY d.attempt_order DESC LIMIT 1
		  ) active_attempt ON true
		  LEFT JOIN LATERAL (
	      SELECT jsonb_build_object('runId', r.id, 'lineId', COALESCE(r.line_id, 'default'),
		                 'stageId', COALESCE(r.stage_id, lower(r.environment)), 'listId', r.list_id,
		                 'status', r.status, 'candidateSha', r.candidate_sha,
		                 'pipeline', CASE WHEN attempt.pipeline_id <> '' THEN
		                     jsonb_build_object('id', attempt.pipeline_id, 'url', attempt.pipeline_url) END) || reason_fields(r.reason, r.reason_message) AS run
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
		          'lineId', w.line_id, 'stageId', w.stage_id, 'listId', w.list_id, 'status', 'queued', 'readyAt', w.ready_at)
		          || w.reason_message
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
