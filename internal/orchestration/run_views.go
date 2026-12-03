package orchestration

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/store"
)

type CardStepSummary struct {
	CardID   string                 `json:"cardId"`
	InputSHA string                 `json:"inputSha"`
	Status   domain.MergeStepStatus `json:"status"`
}

type ListRunSummary struct {
	ID     string            `json:"id"`
	ListID string            `json:"listId"`
	Status domain.RunStatus  `json:"status"`
	Steps  []CardStepSummary `json:"steps"`
}

// ListRunSummaries starts from visible lists so an older list retains its last
// run regardless of how many newer runs other lists have accumulated.
func (q *Queries) ListRunSummaries(ctx context.Context, boardID string) ([]ListRunSummary, error) {
	board, err := uuid(boardID)
	if err != nil {
		return nil, err
	}
	rows, err := q.db.Query(ctx, `
		SELECT r.id::text, l.id::text, r.status, COALESCE(steps.items, '[]'::jsonb)
		FROM board_lists l
		JOIN LATERAL (
			SELECT r.id, r.status FROM orchestration_runs r
			WHERE r.board_id = l.board_id AND r.list_id = l.id AND r.line_id IS NULL
			ORDER BY r.created_at DESC, r.id DESC LIMIT 1
		) r ON true
		LEFT JOIN deployment_line_release_batches batch ON (batch.board_id, batch.list_id) = (l.board_id, l.id)
		LEFT JOIN LATERAL (
			SELECT jsonb_agg(jsonb_build_object('cardId', m.card_id, 'inputSha', m.input_sha, 'status', m.status)
			                 ORDER BY m.ordinal) AS items
			FROM orchestration_merge_steps m
			JOIN cards c ON c.id = m.card_id AND c.board_id = l.board_id AND c.archived_at IS NULL AND c.sha = m.input_sha
			JOIN deployment_line_assignments a ON (a.board_id, a.card_id) = (c.board_id, c.id)
				AND (a.line_id, a.stage_id) = (COALESCE(batch.line_id, 'default'), COALESCE(batch.stage_id, l.kind))
				AND a.release_list_id IS NOT DISTINCT FROM batch.list_id
			WHERE m.run_id = r.id
		) steps ON true
		WHERE l.board_id = $1 AND l.archived_at IS NULL AND l.kind <> 'local'
		ORDER BY l.position, l.id
	`, board)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]ListRunSummary{}, rows, func(row pgx.CollectableRow) (ListRunSummary, error) {
		var run ListRunSummary
		err := row.Scan(&run.ID, &run.ListID, &run.Status, &run.Steps)
		return run, err
	})
}

const (
	RunHistoryPageSize    = 25
	RunHistoryMaxPageSize = 100
)

var ErrInvalidHistoryCursor = errors.New("invalid run history cursor")

type RunHistoryItem struct {
	ID                string                  `json:"id"`
	ListID            string                  `json:"listId,omitempty"`
	ReleaseKey        string                  `json:"releaseKey,omitempty"`
	Environment       domain.Environment      `json:"environment"`
	LineID            string                  `json:"lineId"`
	StageID           string                  `json:"stageId"`
	TargetID          string                  `json:"targetId"`
	TargetEnvironment string                  `json:"targetEnvironment"`
	CreatedAt         time.Time               `json:"createdAt"`
	CandidateSHA      string                  `json:"candidateSha,omitempty"`
	Status            domain.RunStatus        `json:"status"`
	DeploymentStatus  domain.DeploymentStatus `json:"deploymentStatus,omitempty"`
	Pipeline          *domain.Pipeline        `json:"pipeline,omitempty"`
}

type RunHistoryPage struct {
	BoardID    string           `json:"boardId"`
	Items      []RunHistoryItem `json:"items"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

func (q *Queries) RunHistory(ctx context.Context, boardID, cursor string, limit int) (RunHistoryPage, error) {
	return q.RunHistoryForTarget(ctx, boardID, "", cursor, limit)
}

func (q *Queries) RunHistoryForTarget(ctx context.Context, boardID, targetID, cursor string, limit int) (RunHistoryPage, error) {
	if targetID != "" && !lineIdentifier.MatchString(targetID) {
		return RunHistoryPage{}, fmt.Errorf("%w: invalid targetId", store.ErrInvalid)
	}
	board, err := uuid(boardID)
	if err != nil {
		return RunHistoryPage{}, err
	}
	predicate := ""
	args := []any{board, limit + 1}
	if cursor != "" {
		// The encoded board UUID, timestamp, run UUID and optional target fit in this bound.
		if len(cursor) > 256 {
			return RunHistoryPage{}, ErrInvalidHistoryCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		parts := strings.Split(string(decoded), "|")
		if err != nil || (targetID == "" && len(parts) != 3) ||
			(targetID != "" && (len(parts) != 4 || parts[3] != targetID)) || parts[0] != board.String() {
			return RunHistoryPage{}, ErrInvalidHistoryCursor
		}
		createdAt, timeErr := time.Parse(time.RFC3339Nano, parts[1])
		id, idErr := uuid(parts[2])
		if timeErr != nil || idErr != nil {
			return RunHistoryPage{}, ErrInvalidHistoryCursor
		}
		predicate = " AND (created_at, id) < ($3, $4)"
		args = append(args, createdAt, id)
	}
	if targetID != "" {
		predicate += fmt.Sprintf(" AND "+runTargetID+" = $%d", len(args)+1)
		args = append(args, targetID)
	}
	rows, err := q.db.Query(ctx, `
		WITH page AS MATERIALIZED (
			SELECT id, board_id, list_id, release_key, environment, line_id, stage_id, target_id,
			       target_environment, config_revision, created_at, candidate_sha, status
			FROM orchestration_runs r WHERE board_id = $1`+predicate+`
			ORDER BY created_at DESC, id DESC LIMIT $2
		)
		SELECT r.id::text, COALESCE(r.list_id::text, ''), r.release_key, r.environment,
		       `+runOriginProjection+`, r.created_at, r.candidate_sha, r.status,
		       COALESCE(attempt.status, ''), attempt.pipeline
		FROM page r
		LEFT JOIN LATERAL (
			SELECT d.status, COALESCE(NULLIF(d.evidence->'pipeline', 'null'::jsonb), CASE WHEN d.pipeline_id <> '' THEN
			           jsonb_build_object('id', d.pipeline_id, 'url', d.pipeline_url) END) AS pipeline
			FROM orchestration_dispatches request JOIN orchestration_deployments d USING (operation_id)
			WHERE request.run_id = r.id AND NOT request.publication
			ORDER BY d.attempt_order DESC LIMIT 1
		) attempt ON true
		ORDER BY r.created_at DESC, r.id DESC
	`, args...)
	if err != nil {
		return RunHistoryPage{}, err
	}
	items, err := pgx.AppendRows(make([]RunHistoryItem, 0, limit+1), rows, func(row pgx.CollectableRow) (RunHistoryItem, error) {
		var run RunHistoryItem
		err := row.Scan(&run.ID, &run.ListID, &run.ReleaseKey, &run.Environment, &run.LineID, &run.StageID,
			&run.TargetID, &run.TargetEnvironment, &run.CreatedAt, &run.CandidateSHA, &run.Status, &run.DeploymentStatus, &run.Pipeline)
		return run, err
	})
	if err != nil {
		return RunHistoryPage{}, err
	}
	page := RunHistoryPage{BoardID: board.String(), Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		last := items[limit-1]
		value := page.BoardID + "|" + last.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + last.ID
		if targetID != "" {
			value += "|" + targetID
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(value))
	}
	return page, nil
}

type EnvironmentFailure struct {
	RunID    string                  `json:"runId"`
	Status   domain.DeploymentStatus `json:"status"`
	At       time.Time               `json:"at"`
	Reason   string                  `json:"reason,omitempty"`
	Pipeline *domain.Pipeline        `json:"pipeline,omitempty"`
}

// LatestLegacyEnvironmentFailure serves the legacy dialog fallback. A run with
// a failed attempt may have been superseded, or belong to an archived list.
func (q *Queries) LatestLegacyEnvironmentFailure(ctx context.Context, boardID string, env domain.Environment) (*EnvironmentFailure, error) {
	board, err := uuid(boardID)
	if err != nil {
		return nil, err
	}
	var failure EnvironmentFailure
	err = q.db.QueryRow(ctx, `
		SELECT r.id::text, d.status, COALESCE(d.finished_at, d.started_at), d.reason,
		       CASE WHEN d.pipeline_id <> '' THEN jsonb_build_object('id', d.pipeline_id, 'url', d.pipeline_url) END
		FROM orchestration_deployments d
		JOIN orchestration_dispatches request USING (operation_id)
		JOIN orchestration_runs r ON (r.board_id, r.id) = (request.board_id, request.run_id)
		WHERE request.board_id = $1 AND r.environment = $2 AND r.line_id IS NULL AND NOT request.publication
		  AND d.status IN ('ci_failed', 'deployment_failed')
		ORDER BY COALESCE(d.finished_at, d.started_at) DESC, d.attempt_order DESC LIMIT 1
	`, board, env).Scan(&failure.RunID, &failure.Status, &failure.At, &failure.Reason, &failure.Pipeline)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &failure, err
}
