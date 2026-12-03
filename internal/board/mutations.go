package board

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/store"
)

var (
	errReleaseExists   = errors.New("release key already exists")
	errReleaseScope    = errors.New("invalid release scope")
	errInvalidPosition = errors.New("beforeCardId must identify another card in the destination list")
)

type revisionConflict struct {
	current domain.Revision
}

func (revisionConflict) Error() string { return "board revision conflict" }

func lockRevision(ctx context.Context, tx pgx.Tx, board store.Board) (domain.Revision, error) {
	var revision domain.Revision
	err := tx.QueryRow(ctx, `
		SELECT revision FROM boards WHERE id = $1 AND workspace_id = $2 FOR UPDATE
	`, board.ID, board.WorkspaceID).Scan(&revision)
	return revision, err
}

type createReleaseRequest struct {
	ReleaseKey       string          `json:"releaseKey"`
	LineID           string          `json:"lineId"`
	StageID          string          `json:"stageId"`
	ReleaseStageID   string          `json:"releaseStageId"`
	ExpectedRevision domain.Revision `json:"expectedRevision"`
}

func (r createReleaseRequest) configured() bool {
	return r.LineID != "" || r.StageID != "" || r.ReleaseStageID != "" || r.ExpectedRevision != 0
}

func insertRelease(ctx context.Context, tx pgx.Tx, board store.Board, request createReleaseRequest) error {
	if _, err := lockRevision(ctx, tx, board); err != nil {
		return err
	}
	if err := validateReleaseScope(ctx, tx, board.ID, request); err != nil {
		return err
	}
	var listID string
	err := tx.QueryRow(ctx, `
		INSERT INTO board_lists (board_id, kind, position, release_key)
		SELECT $1, 'release', COALESCE(MAX(position) + 1, 0), $2 FROM board_lists WHERE board_id = $1
		ON CONFLICT (board_id, release_key) DO NOTHING
		RETURNING id
	`, board.ID, request.ReleaseKey).Scan(&listID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errReleaseExists
	}
	if err != nil {
		return err
	}
	if request.configured() {
		_, err := tx.Exec(ctx, `UPDATE deployment_line_release_batches
			SET line_id=$3, stage_id=$4, release_stage_id=$5 WHERE board_id=$1 AND list_id=$2`,
			board.ID, listID, request.LineID, request.StageID, request.ReleaseStageID)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE boards SET revision = revision + 1 WHERE id = $1`, board.ID)
	return err
}

func validateReleaseScope(ctx context.Context, tx pgx.Tx, boardID string, request createReleaseRequest) error {
	configured := request.configured()
	if !configured {
		request.LineID, request.StageID, request.ReleaseStageID = "default", "uat", "release"
	}
	var revision domain.Revision
	var valid bool
	err := tx.QueryRow(ctx, `
		SELECT b.lines_revision, EXISTS (
			SELECT 1 FROM jsonb_array_elements(c.topology->'lines') AS line(data)
			CROSS JOIN LATERAL jsonb_array_elements(line.data->'stages') WITH ORDINALITY AS source(data, step)
			CROSS JOIN LATERAL jsonb_array_elements(line.data->'stages') WITH ORDINALITY AS formal(data, step)
			WHERE line.data->>'id' = $2 AND source.data->>'id' = $3 AND formal.data->>'id' = $4
			  AND source.data->>'kind' = 'deploy' AND formal.data->>'kind' = 'release'
			  AND (NOT $5::boolean OR source.step < formal.step)
		) FROM boards b JOIN deployment_line_configs c
		  ON (c.board_id,c.revision) = (b.id,b.lines_config_revision) WHERE b.id=$1
	`, boardID, request.LineID, request.StageID, request.ReleaseStageID, configured).Scan(&revision, &valid)
	if err != nil {
		return err
	}
	if configured && request.ExpectedRevision != revision {
		return revisionConflict{revision}
	}
	if !valid || (configured && request.LineID == "default") {
		return errReleaseScope
	}
	return nil
}

func applyMove(ctx context.Context, tx pgx.Tx, board store.Board, scope provider.CardMoveScope, actorID string, request domain.MoveCard) error {
	current, err := lockRevision(ctx, tx, board)
	if err != nil {
		return err
	}
	if request.ExpectedRevision != current {
		return revisionConflict{current}
	}
	// Recheck the scope after taking the lock. The move policy runs outside the transaction.
	liveScope, err := readMoveScope(ctx, tx, board, scope.CardID, scope.ToListID)
	if err != nil {
		return err
	}
	if liveScope != scope {
		return revisionConflict{current}
	}
	return MovePlacement(ctx, tx, scope, actorID, request.BeforeCardID)
}

// MovePlacement updates legacy order, audit history and rebuilds. Callers lock
// the board and validate the scope against the current placement in the transaction.
func MovePlacement(ctx context.Context, tx pgx.Tx, scope provider.CardMoveScope, actorID, beforeCardID string) error {
	source, err := readCardOrder(ctx, tx, scope.BoardID, scope.FromListID)
	if err != nil {
		return err
	}
	fromPosition := slices.Index(source, scope.CardID)
	if fromPosition == -1 {
		return pgx.ErrNoRows
	}
	source = slices.Delete(source, fromPosition, fromPosition+1)
	sameList := scope.FromListID == scope.ToListID
	destination := source
	if !sameList {
		destination, err = readCardOrder(ctx, tx, scope.BoardID, scope.ToListID)
		if err != nil {
			return err
		}
	}
	toPosition := len(destination)
	if beforeCardID != "" {
		toPosition = slices.Index(destination, strings.ToLower(beforeCardID))
		if toPosition == -1 {
			return errInvalidPosition
		}
	}
	if sameList && fromPosition == toPosition {
		return nil
	}
	var publishing bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM release_publish_jobs
		WHERE board_id=$1 AND list_id IN ($2,$3) AND phase IN ('applying_main','main_applied','deploying','archiving'))`,
		scope.BoardID, scope.FromListID, scope.ToListID).Scan(&publishing); err != nil {
		return err
	}
	if publishing {
		return store.ErrReleasePublishing
	}
	changedAt := time.Now().UTC()
	if !sameList {
		if err := writeCardOrder(ctx, tx, scope, scope.FromListID, source, changedAt); err != nil {
			return err
		}
	}
	destination = slices.Insert(destination, toPosition, scope.CardID)
	if err := writeCardOrder(ctx, tx, scope, scope.ToListID, destination, changedAt); err != nil {
		return err
	}
	if err := rebuildChangedLists(ctx, tx, scope, changedAt); err != nil {
		return err
	}
	var next domain.Revision
	if err := tx.QueryRow(ctx, `
		UPDATE boards SET revision = revision + 1 WHERE id = $1 RETURNING revision
	`, scope.BoardID).Scan(&next); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO card_moves (board_id, board_revision, card_id, actor_id, from_list_id, to_list_id, from_position, to_position, moved_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, scope.BoardID, next, scope.CardID, actorID, scope.FromListID, scope.ToListID, fromPosition, toPosition, changedAt)
	return err
}

func readCardOrder(ctx context.Context, tx pgx.Tx, boardID, listID string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text FROM cards
		WHERE board_id = $1 AND list_id = $2 AND archived_at IS NULL
		ORDER BY position, id
	`, boardID, listID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func writeCardOrder(ctx context.Context, tx pgx.Tx, scope provider.CardMoveScope, listID string, order []string, changedAt time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE cards AS card
		SET list_id = $2, position = ordered.ordinality - 1,
		    updated_at = CASE WHEN card.id = $3 THEN $5 ELSE card.updated_at END
		FROM unnest($4::text[]) WITH ORDINALITY AS ordered(id, ordinality)
		WHERE card.board_id = $1 AND card.id = ordered.id::uuid AND card.archived_at IS NULL
	`, scope.BoardID, listID, scope.CardID, order, changedAt)
	return err
}

func rebuildChangedLists(ctx context.Context, tx pgx.Tx, scope provider.CardMoveScope, changedAt time.Time) error {
	if _, err := tx.Exec(ctx, `
		UPDATE board_lists SET revision = revision + 1
		WHERE board_id = $1 AND id IN ($2, $3)
	`, scope.BoardID, scope.FromListID, scope.ToListID); err != nil {
		return err
	}
	if err := store.QueueRebuild(ctx, tx, scope.BoardID, scope.FromListID, changedAt); err != nil {
		return err
	}
	if scope.FromListID != scope.ToListID {
		return store.QueueRebuild(ctx, tx, scope.BoardID, scope.ToListID, changedAt)
	}
	return nil
}
