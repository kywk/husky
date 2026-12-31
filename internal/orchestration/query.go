package orchestration

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/domain"
	"husky/internal/message"
)

type Queryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Queries returns board-scoped read models. The caller authorizes the board before
// querying its contents. A pgx.Tx can be used to share the board service's transaction.
type Queries struct {
	db Queryer
}

func NewQueries(db Queryer) *Queries {
	return &Queries{db: db}
}

func uuid(id string) (pgtype.UUID, error) {
	var value pgtype.UUID
	if err := value.Scan(id); err != nil || !value.Valid {
		return pgtype.UUID{}, pgx.ErrNoRows
	}
	return value, nil
}

// RunBoardID resolves the resource scope for authorization before any run details are loaded.
func (q *Queries) RunBoardID(ctx context.Context, runID string) (string, error) {
	id, err := uuid(runID)
	if err != nil {
		return "", err
	}
	var boardID string
	err = q.db.QueryRow(ctx, `SELECT board_id::text FROM orchestration_runs WHERE id = $1`, id).Scan(&boardID)
	return boardID, err
}

const runTargetID = `COALESCE(r.target_id, (SELECT t.target_id FROM orchestration_line_target_names t
	                WHERE t.board_id = r.board_id AND t.config_revision = COALESCE(r.config_revision, 1)
	                  AND t.target_environment = r.target_environment LIMIT 1), lower(r.environment))`

const runOriginProjection = `
	       COALESCE(r.line_id, 'default'), COALESCE(r.stage_id, lower(r.environment)),
	       ` + runTargetID + `, r.target_environment
`

const runProjection = `
	SELECT r.id::text, r.board_id::text, COALESCE(r.list_id::text, ''), r.release_key, r.environment,
	       r.created_at, r.snapshot, r.preview_ref, r.success_ref, r.candidate_sha, r.status, reason_fields(r.reason, r.reason_message),
	       COALESCE((
	           SELECT jsonb_agg(jsonb_build_object(
	               'kind', m.kind, 'cardId', m.card_id, 'inputSha', m.input_sha,
	               'status', m.status, 'resultSha', m.result_sha, 'conflictFiles', m.conflict_files
	           ) ORDER BY m.ordinal)
	             FROM orchestration_merge_steps m WHERE m.run_id = r.id
	       ), '[]'::jsonb),
	       COALESCE((
	           SELECT jsonb_agg(jsonb_build_object(
	               'operationId', d.operation_id, 'status', d.status,
	               'pipeline', CASE WHEN d.pipeline_id <> '' THEN
	                   jsonb_build_object('id', d.pipeline_id, 'url', d.pipeline_url) END,
	               'deploymentId', d.deployment_id, 'startedAt', d.started_at,
	               'finishedAt', d.finished_at, 'evidence', d.evidence
	           ) || reason_fields(d.reason, d.reason_message) ORDER BY d.attempt_order)
	             FROM orchestration_dispatches request
	             JOIN orchestration_deployments d USING (operation_id)
	            WHERE request.run_id = r.id AND NOT request.publication
	       ), '[]'::jsonb),
	       ` + runOriginProjection + `, COALESCE(r.config_revision, 0),
	       CASE WHEN r.candidate_sha <> '' THEN COALESCE(r.candidate_run_id, r.id)::text ELSE '' END,
	       COALESCE(NULLIF(r.artifact_id, ''), (
	          SELECT d.evidence->>'artifactId' FROM orchestration_dispatches request JOIN orchestration_deployments d USING (operation_id)
	           WHERE request.run_id = r.id AND NOT request.publication AND d.status = 'succeeded'
	           ORDER BY d.attempt_order DESC LIMIT 1
	       ), ''), r.target_config
	  FROM orchestration_runs r
`

func scanRun(row pgx.Row) (domain.Run, error) {
	var run domain.Run
	err := row.Scan(&run.ID, &run.BoardID, &run.ListID, &run.ReleaseKey, &run.Environment,
		&run.CreatedAt, &run.Snapshot, &run.PreviewRef, &run.SuccessRef, &run.CandidateSHA, &run.Status, &run.Message,
		&run.Steps, &run.Deployments, &run.LineID, &run.StageID, &run.TargetID,
		&run.TargetEnvironment, &run.ConfigurationRevision, &run.CandidateID, &run.ArtifactID, &run.TargetConfig)
	return run, err
}

func (q *Queries) GetRun(ctx context.Context, boardID, runID string) (domain.Run, error) {
	board, err := uuid(boardID)
	if err != nil {
		return domain.Run{}, err
	}
	run, err := uuid(runID)
	if err != nil {
		return domain.Run{}, err
	}
	return scanRun(q.db.QueryRow(ctx, runProjection+` WHERE r.board_id = $1 AND r.id = $2`, board, run))
}

func (q *Queries) ListRuns(ctx context.Context, boardID string) ([]domain.Run, error) {
	board, err := uuid(boardID)
	if err != nil {
		return nil, err
	}
	return q.collectRuns(ctx, runProjection+` WHERE r.board_id = $1 AND r.line_id IS NULL ORDER BY r.created_at DESC, r.id DESC`, board)
}

func (q *Queries) collectRuns(ctx context.Context, query string, args ...any) ([]domain.Run, error) {
	rows, err := q.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := make([]domain.Run, 0)
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (q *Queries) LatestCardRun(ctx context.Context, boardID, cardID string) (domain.Run, error) {
	board, err := uuid(boardID)
	if err != nil {
		return domain.Run{}, err
	}
	card, err := uuid(cardID)
	if err != nil {
		return domain.Run{}, err
	}
	return scanRun(q.db.QueryRow(ctx, runProjection+`
		WHERE r.board_id = $1 AND r.line_id IS NULL AND r.id = (
		    SELECT c.run_id FROM orchestration_card_runs c JOIN orchestration_runs legacy ON legacy.id = c.run_id AND legacy.line_id IS NULL
		     WHERE c.board_id = $1 AND c.card_id = $2 ORDER BY c.created_at DESC, c.run_id DESC LIMIT 1
		)
	`, board, card))
}

var environmentCheckPending = `jsonb_build_object('reason', '` + message.EnvironmentCheckPending.Reason +
	`', 'reasonCode', '` + message.EnvironmentCheckPending.ReasonCode + `')`

var environmentsProjection = `
	WITH targets AS MATERIALIZED (SELECT * FROM orchestration_targets WHERE board_id = $1)
	SELECT t.environment, jsonb_build_object(
	    'state', CASE WHEN p.board_id IS NOT NULL AND p.run_id IS DISTINCT FROM t.active_run_id THEN 'deploying'
	                  WHEN p.operation_id IS NOT NULL THEN 'deploying' ELSE t.state END,
	    'current', CASE WHEN t.state <> 'unknown' THEN
	        jsonb_set(COALESCE(physical.version, current_version.version), '{environment}', to_jsonb(t.environment)) END,
	    'lastSuccessful', jsonb_set(COALESCE(physical.version, last_success.version), '{environment}', to_jsonb(t.environment)),
	    'active', CASE WHEN d.operation_id IS NOT NULL THEN jsonb_build_object(
	        'runId', r.id, 'listId', r.list_id, 'releaseKey', r.release_key,
	        'candidateSha', r.candidate_sha, 'startedAt', d.started_at,
	        'pipeline', CASE WHEN d.pipeline_id <> '' THEN
	            jsonb_build_object('id', d.pipeline_id, 'url', d.pipeline_url) END
	    ) END,
	    'queue', COALESCE(queue.items, '[]'::jsonb),
	    'waitingReason', waiting.message->>'reason', 'waitingReasonCode', waiting.message->>'reasonCode',
	    'waitingReasonParams', waiting.message->'reasonParams'
	)
	  FROM targets t
	  LEFT JOIN targets upstream ON upstream.board_id = t.board_id AND upstream.environment = t.upstream
	  LEFT JOIN orchestration_physical_versions physical ON physical.board_id = t.board_id AND physical.target_environment = t.target_environment
	  LEFT JOIN orchestration_target_reservations p ON p.board_id = t.board_id AND p.target_environment = t.target_environment
	  LEFT JOIN orchestration_versions current_version ON current_version.operation_id = t.current_operation_id
	  LEFT JOIN orchestration_versions last_success ON last_success.operation_id = t.last_success_operation_id
	  LEFT JOIN orchestration_runs r ON r.id = t.active_run_id
	  LEFT JOIN orchestration_dispatches request ON request.run_id = r.id AND request.environment = t.environment AND NOT request.publication
	       AND r.status IN ('deploying', 'awaiting_reconciliation')
	  LEFT JOIN orchestration_deployments d ON d.operation_id = request.operation_id
	  LEFT JOIN LATERAL (
	      SELECT jsonb_agg(jsonb_build_object(
	          'listId', i.list_id, 'releaseKey', i.release_key,
	          'listRevision', i.target_revision, 'readyAt', i.ready_at
	      ) ORDER BY i.queue_position) AS items
	        FROM orchestration_queue i WHERE i.board_id = t.board_id AND i.environment = t.environment
	  ) queue ON true
	  CROSS JOIN LATERAL (SELECT CASE
	      WHEN t.state = 'unknown' AND t.observation_reason <> '' THEN reason_fields(t.observation_reason, t.observation_message)
	      WHEN t.state = 'unknown' OR (t.observation_at IS NOT NULL AND t.active_run_id IS NULL) THEN ` + environmentCheckPending + `
	      WHEN t.upstream_wait <> '' AND t.has_queue THEN t.upstream_message
	      ELSE COALESCE(CASE WHEN t.has_queue THEN orchestration_physical_upstream_message(t.board_id, upstream.target_environment) END,
	          CASE WHEN t.active_run_id IS NULL THEN reason_fields(t.scheduler_reason, t.scheduler_message) END)
	  END AS message) waiting
	 WHERE t.board_id = $1
`

func (q *Queries) Environments(ctx context.Context, boardID string) (map[domain.Environment]domain.EnvironmentStatus, error) {
	board, err := uuid(boardID)
	if err != nil {
		return nil, err
	}
	rows, err := q.db.Query(ctx, environmentsProjection, board)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[domain.Environment]domain.EnvironmentStatus, 3)
	for rows.Next() {
		var env domain.Environment
		var status domain.EnvironmentStatus
		if err := rows.Scan(&env, &status); err != nil {
			return nil, err
		}
		result[env] = status
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(result) == 0 {
		return nil, pgx.ErrNoRows
	}
	return result, nil
}
