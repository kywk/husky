package orchestration

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
)

type CardPosition struct {
	ColumnID string              `json:"columnId"`
	TargetID string              `json:"targetId"`
	LineID   string              `json:"lineId,omitempty"`
	StageID  string              `json:"stageId,omitempty"`
	Version  CardPositionVersion `json:"version"`
}

type CardPositionVersion struct {
	RunID        string          `json:"runId"`
	CandidateID  string          `json:"candidateId"`
	OperationID  string          `json:"operationId"`
	SHA          string          `json:"sha"`
	ArtifactID   string          `json:"artifactId"`
	Pipeline     domain.Pipeline `json:"pipeline"`
	DeploymentID string          `json:"deploymentId"`
	DeployedAt   time.Time       `json:"deployedAt"`
}

// CardPositions checks membership of the exact card in each known current physical version.
// Planned assignments are intentionally absent from the evidence lookup.
func (q *Queries) CardPositions(ctx context.Context, boardID, cardID, branchRef string) ([]CardPosition, error) {
	rows, err := q.db.Query(ctx, `
		WITH RECURSIVE targets AS (
		    SELECT t.board_id, t.target_id, t.target_environment, t.release_target
		    FROM boards b JOIN orchestration_line_target_names t
		      ON (t.board_id, t.config_revision) = (b.id, b.lines_config_revision)
		    WHERE b.id = $1
		    UNION ALL
		    SELECT b.id, '@legacy-prod', b.production_environment, true FROM boards b
		    WHERE b.id = $1 AND b.production_environment <> '' AND NOT EXISTS (
		        SELECT 1 FROM orchestration_line_target_names t
		        WHERE (t.board_id, t.config_revision, t.target_environment) = (b.id, b.lines_config_revision, b.production_environment))
		), verified AS NOT MATERIALIZED (
		    SELECT v.*, d.run_id, d.publication, COALESCE(r.candidate_run_id, r.id) AS candidate_id
		    FROM orchestration_versions v JOIN orchestration_dispatches d USING (board_id, operation_id)
		    JOIN orchestration_runs r ON (r.board_id, r.id) = (d.board_id, d.run_id)
		    WHERE v.board_id = $1 AND v.version->>'sha' = d.candidate_sha AND v.version->>'sha' = r.candidate_sha
		      AND v.version->>'artifactId' <> '' AND v.version#>>'{pipeline,id}' <> ''
		      AND v.version->>'deploymentId' = v.deployment_id AND v.deployment_id <> '' AND NULLIF(v.version->>'deployedAt', '') IS NOT NULL
		), confirmed AS (
		    SELECT t.target_id, t.target_environment, d.operation_id, d.candidate_id, d.version, d.run_id, d.deployment_id,
		           COALESCE(CASE WHEN t.release_target THEN 'role:PROD' END, role.column_id, 'env:' || t.target_environment) AS column_id
		    FROM targets t
		    LEFT JOIN orchestration_physical_versions pv USING (board_id, target_environment)
		    LEFT JOIN LATERAL (
		        SELECT e.state, e.current_operation_id FROM orchestration_environments e
		        WHERE e.board_id = t.board_id AND e.observed_target = t.target_environment
		        ORDER BY (e.state = 'unknown') DESC, e.observation_at DESC NULLS LAST, e.environment LIMIT 1
		    ) observed ON true
		    JOIN verified d ON (d.board_id, d.target_environment, d.operation_id) = (t.board_id, t.target_environment,
		        CASE WHEN observed.state IS NULL THEN pv.operation_id ELSE observed.current_operation_id END)
		    LEFT JOIN LATERAL (
		        SELECT 'role:' || upper(s.stage_id) AS column_id FROM deployment_line_stages s
		        WHERE (s.board_id, s.target_id) = (t.board_id, t.target_id) AND s.line_id = 'default'
		          AND s.stage_id IN ('dev','sit','uat') ORDER BY s.stage_id LIMIT 1
		    ) role ON true
		    WHERE (NOT t.release_target OR d.publication)
		      AND observed.state IS DISTINCT FROM 'unknown' AND NOT orchestration_target_unverified(t.board_id, t.target_environment)
		      AND NOT EXISTS (
		          SELECT 1 FROM orchestration_dispatches a JOIN orchestration_deployments attempt USING (operation_id)
		          WHERE (a.board_id, a.target_environment) = (t.board_id, t.target_environment)
		            AND a.closed_at IS NULL AND attempt.status = 'unknown')
		), ancestry(target_id, run_id) AS (
		    SELECT target_id, candidate_id FROM confirmed
		    UNION
		    SELECT a.target_id, up.candidate_id
		    FROM ancestry a JOIN orchestration_runs r ON r.board_id = $1 AND r.id = a.run_id
		    JOIN verified up ON up.run_id::text = r.snapshot#>>'{upstream,runId}'
		      AND up.deployment_id = r.snapshot#>>'{upstream,deploymentId}' AND up.version->>'sha' = r.snapshot#>>'{upstream,sha}'
		)
		SELECT c.column_id, c.target_id, COALESCE(c.version->>'lineId', ''), COALESCE(c.version->>'stageId', ''),
		       c.run_id::text, c.candidate_id::text, c.operation_id, c.version->>'sha', c.version->>'artifactId',
		       c.version#>>'{pipeline,id}', COALESCE(c.version#>>'{pipeline,url}', ''), c.deployment_id, (c.version->>'deployedAt')::timestamptz
		FROM confirmed c WHERE EXISTS (
		    SELECT 1 FROM ancestry a JOIN orchestration_runs r ON r.board_id = $1 AND r.id = a.run_id
		    JOIN orchestration_merge_steps m ON m.run_id = r.id AND m.card_id = $2 AND m.kind = 'card' AND m.status = 'merged'
		    JOIN LATERAL jsonb_to_recordset(CASE WHEN jsonb_typeof(r.snapshot->'cards') = 'array'
		           THEN r.snapshot->'cards' ELSE '[]'::jsonb END) AS card("cardId" text, "branchRef" text, sha text, "branchPresent" boolean)
		      ON card."cardId" = m.card_id::text AND card.sha = m.input_sha AND card.sha <> ''
		      AND card."branchRef" = $3 AND card."branchPresent"
		    WHERE a.target_id = c.target_id
		) ORDER BY c.column_id, c.target_id
	`, boardID, cardID, branchRef)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (CardPosition, error) {
		var p CardPosition
		v := &p.Version
		err := row.Scan(&p.ColumnID, &p.TargetID, &p.LineID, &p.StageID, &v.RunID, &v.CandidateID, &v.OperationID,
			&v.SHA, &v.ArtifactID, &v.Pipeline.ID, &v.Pipeline.URL, &v.DeploymentID, &v.DeployedAt)
		v.DeployedAt = v.DeployedAt.UTC()
		return p, err
	})
}
