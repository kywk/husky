package board

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/branchref"
	"husky/internal/domain"
	"husky/internal/governance"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

type archiveRequest struct {
	ExpectedRevision domain.Revision `json:"expectedRevision"`
	Reason           string          `json:"reason"`
}

func (h handler) archiveOrphan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	var input archiveRequest
	if !decodeBody(w, r, &input) {
		return
	}
	input.Reason = strings.TrimSpace(input.Reason)
	if input.ExpectedRevision <= 0 || !validCardText(input.Reason, 500) {
		writeCode(w, 400, "invalid_request")
		return
	}
	id, ok := parseCardUUID(r.PathValue("card"))
	if !ok {
		server.WriteError(w, store.ErrNotFound)
		return
	}
	scope := provider.CardMoveScope{WorkspaceID: board.WorkspaceID, BoardID: board.ID, CardID: id.String()}
	err = h.db.Pool().QueryRow(ctx, `SELECT list_id FROM cards WHERE board_id=$1 AND id=$2`, board.ID, id).Scan(&scope.FromListID)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	scope.ToListID = scope.FromListID
	if err = h.server.AuthorizeCardMove(ctx, scope); err != nil {
		server.WriteError(w, err)
		return
	}
	actor, _ := server.SubjectFromContext(ctx)
	err = pgx.BeginFunc(ctx, h.db.Pool(), func(tx pgx.Tx) error {
		revision, err := lockRevision(ctx, tx, board)
		if err != nil {
			return err
		}
		if revision != input.ExpectedRevision {
			return revisionConflict{revision}
		}
		return archiveCard(ctx, tx, scope, actor.ID, input.Reason)
	})
	respondCard(w, 200, map[string]any{"cardId": scope.CardID, "revision": input.ExpectedRevision + 1, "archived": true}, err)
}

func archiveCard(ctx context.Context, tx pgx.Tx, scope provider.CardMoveScope, actor, reason string) error {
	board, card, list := scope.BoardID, scope.CardID, scope.FromListID
	// 0007 的觸發器會刪除指派並排入重建，先記下受影響的部署階段。
	rows, err := tx.Query(ctx, `SELECT line_id,stage_id,release_list_id::text FROM deployment_line_assignments
		WHERE board_id=$1 AND card_id=$2`, board, card)
	if err != nil {
		return err
	}
	type stage struct {
		Line, Stage string
		Batch       *string
	}
	stages, err := pgx.CollectRows(rows, pgx.RowToStructByPos[stage])
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE cards SET archived_at=clock_timestamp(),archived_reason=$4,archived_by=$5
		WHERE board_id=$1 AND id=$2 AND list_id=$3 AND NOT branch_present AND archived_at IS NULL`, board, card, list, reason, actor)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return cardRouteError{409, "branch_still_present"}
	}
	for _, s := range stages {
		_, err = tx.Exec(ctx, `DELETE FROM deployment_line_rebuild_intents i
			WHERE (board_id,line_id,stage_id)=($1,$2,$3) AND release_list_id IS NOT DISTINCT FROM $4::uuid
			AND NOT EXISTS (SELECT 1 FROM deployment_line_assignments a
				WHERE (a.board_id,a.line_id,a.stage_id)=(i.board_id,i.line_id,i.stage_id)
				AND a.release_list_id IS NOT DISTINCT FROM i.release_list_id)`, board, s.Line, s.Stage, s.Batch)
		if err != nil {
			return err
		}
	}
	if err = rebuildChangedLists(ctx, tx, scope, time.Now().UTC()); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM rebuild_intents WHERE board_id=$1 AND list_id=$2
		AND NOT EXISTS (SELECT 1 FROM deployment_line_assignments WHERE board_id=$1 AND legacy_list_id=$2)`, board, list); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE boards SET revision=revision+1 WHERE id=$1`, board); err != nil {
		return err
	}
	return governance.Record(ctx, tx, governance.Event{BoardID: board, ActorID: actor, Action: governance.CardOrphanArchived, SubjectID: card, Detail: map[string]any{"reason": reason, "listId": list}})
}

type ticketKeyChange struct {
	CardID       string `json:"cardId"`
	BranchRef    string `json:"branchRef"`
	OldTicketKey string `json:"oldTicketKey"`
	NewTicketKey string `json:"newTicketKey"`
}

func (h handler) reextractTicketKeys(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.RequireBoardAdmin(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	var input struct {
		DryRun *bool `json:"dryRun"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	if input.DryRun == nil {
		writeCode(w, 400, "invalid_request")
		return
	}
	actor, _ := server.SubjectFromContext(ctx)
	changes := make([]ticketKeyChange, 0)
	opts := pgx.TxOptions{}
	if *input.DryRun {
		opts = pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	}
	err = pgx.BeginTxFunc(ctx, h.db.Pool(), opts, func(tx pgx.Tx) error {
		if !*input.DryRun {
			if _, err := lockRevision(ctx, tx, board); err != nil {
				return err
			}
		}
		var pattern string
		if err := tx.QueryRow(ctx, `SELECT ticket_key_pattern FROM boards WHERE id=$1`, board.ID).Scan(&pattern); err != nil {
			return err
		}
		key, err := regexp.Compile(pattern)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT c.id,c.branch_ref,c.ticket_key FROM cards c
				JOIN board_lists l ON (l.board_id,l.id)=(c.board_id,c.list_id)
				WHERE c.board_id=$1 AND c.archived_at IS NULL AND l.archived_at IS NULL ORDER BY c.branch_ref`, board.ID)
		if err != nil {
			return err
		}
		var item ticketKeyChange
		_, err = pgx.ForEachRow(rows, []any{&item.CardID, &item.BranchRef, &item.OldTicketKey}, func() error {
			item.NewTicketKey = branchref.TicketKey(key, item.BranchRef)
			if item.NewTicketKey != item.OldTicketKey {
				changes = append(changes, item)
			}
			return nil
		})
		if err != nil || *input.DryRun {
			return err
		}
		if len(changes) > 0 {
			_, err = tx.Exec(ctx, `UPDATE cards c SET ticket_key=x."newTicketKey"
				FROM jsonb_to_recordset($2::jsonb) AS x("cardId" uuid,"newTicketKey" text)
				WHERE c.board_id=$1 AND c.id=x."cardId" AND c.archived_at IS NULL`, board.ID, changes)
			if err != nil {
				return err
			}
		}
		return governance.Record(ctx, tx, governance.Event{BoardID: board.ID, ActorID: actor.ID, Action: governance.BoardTicketKeysReextracted, SubjectID: board.ID, Detail: map[string]any{"changedCount": len(changes)}})
	})
	respond(w, 200, map[string]any{"dryRun": *input.DryRun, "changes": changes, "changedCount": len(changes)}, err)
}
