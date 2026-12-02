package orchestration

import (
	"context"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
)

type CardKey struct {
	BoardID string `json:"board_id"`
	CardID  string `json:"card_id"`
}

type RunKey struct {
	BoardID string `json:"board_id"`
	RunID   string `json:"run_id"`
}

func (q *Queries) LatestLegacyCardRunKeys(ctx context.Context, cards []CardKey) (map[CardKey]RunKey, error) {
	rows, err := q.db.Query(ctx, `
		SELECT DISTINCT ON (c.board_id, c.card_id) c.board_id::text, c.card_id::text, r.id::text
		FROM jsonb_to_recordset($1::jsonb) AS c(board_id uuid, card_id uuid)
		JOIN orchestration_merge_steps m ON m.card_id = c.card_id
		JOIN orchestration_runs r ON (r.board_id, r.id) = (c.board_id, m.run_id)
		WHERE r.line_id IS NULL
		ORDER BY c.board_id, c.card_id, r.created_at DESC, r.id DESC
	`, cards)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[CardKey]RunKey)
	for rows.Next() {
		var card CardKey
		var runID string
		if err := rows.Scan(&card.BoardID, &card.CardID, &runID); err != nil {
			return nil, err
		}
		result[card] = RunKey{BoardID: card.BoardID, RunID: runID}
	}
	return result, rows.Err()
}

func (q *Queries) GetRuns(ctx context.Context, keys []RunKey) (map[RunKey]domain.Run, error) {
	runs, err := q.collectRuns(ctx, runProjection+`
		JOIN jsonb_to_recordset($1::jsonb) AS scope(board_id uuid, run_id uuid)
		  ON (r.board_id, r.id) = (scope.board_id, scope.run_id)
	`, keys)
	if err != nil {
		return nil, err
	}
	result := make(map[RunKey]domain.Run, len(runs))
	for _, run := range runs {
		result[RunKey{BoardID: run.BoardID, RunID: run.ID}] = run
	}
	return result, nil
}

type TicketAssignmentScope struct {
	ID                string `json:"id"`
	BoardID           string `json:"board_id"`
	CardID            string `json:"card_id"`
	LineID            string `json:"line_id"`
	StageID           string `json:"stage_id"`
	TargetID          string `json:"target_id"`
	TargetEnvironment string `json:"target_environment"`
	ReleaseListID     string `json:"release_list_id,omitempty"`
	LegacyListID      string `json:"legacy_list_id,omitempty"`
}

type TicketAssignmentProgress struct {
	State       domain.EnvironmentState
	Pending     bool
	LatestRunID string
	LastRunID   string
	LastProof   *domain.DeploymentEvidence
	Current     *TargetVersion
}

func (q *Queries) TicketAssignmentProgress(ctx context.Context, scopes []TicketAssignmentScope) (map[string]TicketAssignmentProgress, error) {
	// A destination can have several matching cards. Expand its run snapshots once
	// and retain only the cards belonging to each assignment at that destination.
	rows, err := q.db.Query(ctx, `
		WITH assignments AS (
		    SELECT a.*, dense_rank() OVER (ORDER BY board_id, line_id, stage_id, target_id,
		        target_environment, release_list_id, legacy_list_id) AS destination
		    FROM jsonb_to_recordset($1::jsonb) AS a(id uuid, board_id uuid, card_id text,
		        line_id text, stage_id text, target_id text, target_environment text, release_list_id uuid, legacy_list_id uuid)
		), destinations AS (
		    SELECT DISTINCT destination, board_id, line_id, stage_id, target_id, target_environment, release_list_id, legacy_list_id
		    FROM assignments
		), eligible AS (
		    SELECT a.id AS assignment_id, r.board_id, r.id AS run_id, r.created_at, a.target_environment
		    FROM destinations d
		    JOIN orchestration_runs r ON r.board_id = d.board_id AND (
		        (r.line_id = d.line_id AND r.stage_id = d.stage_id AND r.target_id = d.target_id
		            AND r.target_environment = d.target_environment AND r.list_id IS NOT DISTINCT FROM d.release_list_id)
		        OR (r.line_id IS NULL AND r.list_id = d.legacy_list_id AND r.target_environment IN (d.target_environment, '')))
		    CROSS JOIN LATERAL (
		        SELECT DISTINCT c."cardId" FROM jsonb_to_recordset(r.snapshot->'cards') AS c("cardId" text)
		    ) card
		    JOIN assignments a ON a.destination = d.destination AND a.card_id = card."cardId"
		), latest AS (
		    SELECT DISTINCT ON (assignment_id) assignment_id, run_id
		    FROM eligible ORDER BY assignment_id, created_at DESC, run_id DESC
		), proof AS (
		    SELECT DISTINCT ON (e.assignment_id) e.assignment_id, e.run_id, deployment.evidence
		    FROM eligible e JOIN orchestration_dispatches d ON (d.board_id, d.run_id) = (e.board_id, e.run_id)
		    JOIN orchestration_deployments deployment ON deployment.operation_id = d.operation_id
		    WHERE NOT d.publication AND d.target_environment = e.target_environment
		      AND deployment.status = 'succeeded' AND deployment.evidence IS NOT NULL
		    ORDER BY e.assignment_id, (deployment.evidence->>'deployedAt')::timestamptz DESC NULLS LAST,
		             deployment.finished_at DESC NULLS LAST, deployment.operation_id DESC
		), targets AS MATERIALIZED (
		    SELECT b.id AS board_id, t.target_id, `+targetState+` AS state, current.version
		    FROM (SELECT DISTINCT board_id, target_id FROM assignments) scope
		    JOIN boards b ON b.id = scope.board_id
		    JOIN orchestration_line_target_names t
		      ON (t.board_id, t.config_revision, t.target_id) = (b.id, b.lines_config_revision, scope.target_id)
		    `+targetStateJoins+`
		)
		SELECT a.id::text, target.state, intent.board_id IS NOT NULL,
		       COALESCE(latest.run_id::text, ''), COALESCE(proof.run_id::text, ''), proof.evidence,
		       CASE WHEN current_run.run_id IS NOT NULL THEN target.version END
		FROM assignments a JOIN targets target ON (target.board_id, target.target_id) = (a.board_id, a.target_id)
		LEFT JOIN latest ON latest.assignment_id = a.id
		LEFT JOIN proof ON proof.assignment_id = a.id
		LEFT JOIN eligible current_run ON current_run.assignment_id = a.id
		  AND target.state IN ('confirmed', 'deploying') AND target.version->>'lineId' = a.line_id
		  AND target.version->>'stageId' = a.stage_id AND target.version->>'runId' = current_run.run_id::text
		LEFT JOIN deployment_line_rebuild_intents intent
		  ON (intent.board_id, intent.line_id, intent.stage_id, intent.target_id) = (a.board_id, a.line_id, a.stage_id, a.target_id)
		  AND intent.release_list_id IS NOT DISTINCT FROM a.release_list_id
	`, scopes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]TicketAssignmentProgress, len(scopes))
	for rows.Next() {
		var id string
		var progress TicketAssignmentProgress
		if err := rows.Scan(&id, &progress.State, &progress.Pending, &progress.LatestRunID,
			&progress.LastRunID, &progress.LastProof, &progress.Current); err != nil {
			return nil, err
		}
		result[id] = progress
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(result) != len(scopes) {
		return nil, pgx.ErrNoRows
	}
	return result, nil
}
