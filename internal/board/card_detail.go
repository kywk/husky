package board

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/store"
)

type cardDetail struct {
	domain.TicketFields
	BoardID     string                       `json:"boardId"`
	CardID      string                       `json:"cardId"`
	Repository  domain.Repository            `json:"repository"`
	BranchRef   string                       `json:"branchRef"`
	TicketKey   string                       `json:"ticketKey,omitempty"`
	Archived    bool                         `json:"archived"`
	Assignments []cardAssignment             `json:"assignments"`
	Positions   []orchestration.CardPosition `json:"positions"`
	Conflicts   cardConflictPage             `json:"conflicts"`
}

type cardAssignment struct {
	ticketAssignment
	CardID   string `json:"cardId"`
	Position int64  `json:"position"`
}

type cardConflictPage struct {
	Items      []cardConflict `json:"items"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

type cardConflict struct {
	RunID         string   `json:"runId"`
	StepOrdinal   int      `json:"stepOrdinal"`
	InputSHA      string   `json:"inputSha"`
	ConflictFiles []string `json:"conflictFiles"`
	LineID        string   `json:"lineId,omitempty"`
	StageID       string   `json:"stageId,omitempty"`
	createdAt     time.Time
}

func (h *cardCollaboration) getCardDetail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		respondCard(w, 0, nil, err)
		return
	}
	var result cardDetail
	err = pgx.BeginTxFunc(ctx, h.db.Pool(), snapshotRead, func(tx pgx.Tx) error {
		scope, err := h.authorizeCard(r, tx, board)
		if err != nil {
			return err
		}
		page, err := h.getCardPage(r, scope, "conflicts")
		if err != nil {
			return err
		}
		result, err = readCardDetail(ctx, tx, scope, page)
		return err
	})
	respondCard(w, http.StatusOK, result, err)
}

func readCardDetail(ctx context.Context, tx pgx.Tx, scope cardScope, page cardPage) (cardDetail, error) {
	result := cardDetail{
		BoardID: scope.Board.ID, CardID: scope.CardID, Repository: scope.Board.Repository,
		BranchRef: scope.Ref, TicketKey: scope.Ticket, Archived: scope.Archive, Assignments: []cardAssignment{},
	}
	if scope.Ticket != "" {
		metadata, err := store.ReadTicketMetadata(ctx, tx, scope.Board.WorkspaceID, []string{scope.Ticket})
		if err != nil {
			return cardDetail{}, err
		}
		result.TicketFields = metadata[scope.Ticket].TicketFields
	}
	if !scope.Archive {
		placements, err := readTicketPlacements(ctx, tx, []orchestration.CardKey{{BoardID: scope.Board.ID, CardID: scope.CardID}})
		if err != nil {
			return cardDetail{}, err
		}
		for _, placement := range placements {
			result.Assignments = append(result.Assignments, cardAssignment{
				ticketAssignment: placement.ticketAssignment, CardID: scope.CardID, Position: placement.position,
			})
		}
	}
	positions, err := orchestration.NewQueries(tx).CardPositions(ctx, scope.Board.ID, scope.CardID, scope.Ref)
	if err != nil {
		return cardDetail{}, err
	}
	result.Positions = positions
	result.Conflicts, err = readCardConflicts(ctx, tx, scope, page)
	return result, err
}

func readCardConflicts(ctx context.Context, tx pgx.Tx, scope cardScope, page cardPage) (cardConflictPage, error) {
	var afterAt *time.Time
	var afterRun pgtype.UUID
	if page.after.ID != "" {
		afterAt = &page.after.At
		afterRun, _ = parseCardUUID(page.after.ID)
	}
	rows, err := tx.Query(ctx, `
		SELECT r.id::text, m.ordinal, m.input_sha, m.conflict_files,
		       COALESCE(r.line_id, ''), COALESCE(r.stage_id, ''), r.created_at
		FROM orchestration_merge_steps m JOIN orchestration_runs r ON r.id = m.run_id
		WHERE r.board_id = $1 AND m.card_id = $2 AND m.kind = 'card' AND m.status = 'conflict'
		  AND ($3::timestamptz IS NULL OR (r.created_at, r.id, -m.ordinal) < ($3, $4, -$5::integer))
		ORDER BY r.created_at DESC, r.id DESC, m.ordinal ASC LIMIT $6
	`, scope.Board.ID, scope.CardID, afterAt, afterRun, page.after.Ordinal, page.limit+1)
	if err != nil {
		return cardConflictPage{}, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (cardConflict, error) {
		var item cardConflict
		err := row.Scan(&item.RunID, &item.StepOrdinal, &item.InputSHA, &item.ConflictFiles, &item.LineID, &item.StageID, &item.createdAt)
		return item, err
	})
	if err != nil {
		return cardConflictPage{}, err
	}
	result := cardConflictPage{Items: items}
	if len(items) > page.limit {
		last := items[page.limit-1]
		result.NextCursor = page.cursor(cardCursor{At: last.createdAt.UTC(), ID: last.RunID, Ordinal: last.StepOrdinal})
		result.Items = items[:page.limit]
	}
	return result, nil
}
