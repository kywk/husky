package board

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"husky/internal/governance"
	"husky/internal/server"
	"husky/internal/store"
)

const (
	freezeReasonLimit  = 500
	freezeHistoryLimit = 200
)

type freezeList struct {
	Items []governance.Freeze `json:"items"`
}

// listFreezes 只回傳全工作區與呼叫者看得到之看板的凍結期。
func (h handler) listFreezes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspaceID := r.PathValue("id")
	boards, err := h.server.VisibleBoards(ctx, workspaceID)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	visible := make([]string, len(boards))
	for i, board := range boards {
		visible[i] = board.ID
	}
	filter := ` AND cancelled_at IS NULL AND ends_at > clock_timestamp() ORDER BY starts_at, id`
	switch r.URL.Query().Get("includePast") {
	case "", "false":
	case "true":
		filter = ` ORDER BY starts_at DESC, id LIMIT ` + strconv.Itoa(freezeHistoryLimit)
	default:
		writeCode(w, http.StatusBadRequest, "invalid_request")
		return
	}
	rows, err := h.db.Pool().Query(ctx, `SELECT `+governance.FreezeFields+` FROM release_freezes
		WHERE workspace_id=$1 AND (board_id IS NULL OR board_id=ANY($2::uuid[]))`+filter, workspaceID, visible)
	if err != nil {
		respond(w, http.StatusOK, nil, err)
		return
	}
	items, err := pgx.AppendRows([]governance.Freeze{}, rows, func(row pgx.CollectableRow) (governance.Freeze, error) {
		return governance.ScanFreeze(row)
	})
	respond(w, http.StatusOK, freezeList{Items: items}, err)
}

func (h handler) createFreeze(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := h.server.RequireWorkspaceAdmin(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	var input struct {
		BoardID  string    `json:"boardId"`
		StartsAt time.Time `json:"startsAt"`
		EndsAt   time.Time `json:"endsAt"`
		Reason   string    `json:"reason"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	reason, ok := freezeReason(input.Reason)
	if !ok || input.StartsAt.IsZero() || !input.EndsAt.After(input.StartsAt) || !input.EndsAt.After(time.Now()) {
		writeCode(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if input.BoardID != "" {
		board, err := h.server.Board(ctx, input.BoardID)
		if err == nil && board.WorkspaceID != workspace.ID {
			err = store.ErrNotFound
		}
		if err != nil {
			server.WriteError(w, err)
			return
		}
		input.BoardID = board.ID
	}
	subject, _ := server.SubjectFromContext(ctx)
	var freeze governance.Freeze
	err = pgx.BeginFunc(ctx, h.db.Pool(), func(tx pgx.Tx) error {
		// 與發版指令鎖相同的看板列：回應成功後不會再有未檢查到本凍結期的發版工作。
		if _, err := tx.Exec(ctx, `SELECT id FROM boards WHERE workspace_id=$1 AND ($2='' OR id=NULLIF($2,'')::uuid)
			ORDER BY id FOR NO KEY UPDATE`, workspace.ID, input.BoardID); err != nil {
			return err
		}
		freeze, err = governance.ScanFreeze(tx.QueryRow(ctx, `INSERT INTO release_freezes
			(workspace_id, board_id, starts_at, ends_at, reason, created_by)
			VALUES ($1, NULLIF($2,'')::uuid, $3, $4, $5, $6) RETURNING `+governance.FreezeFields,
			workspace.ID, input.BoardID, input.StartsAt, input.EndsAt, reason, subject.ID))
		if err != nil {
			return err
		}
		return recordFreeze(r, tx, workspace.ID, freeze, governance.FreezeCreated, freeze.Reason)
	})
	respond(w, http.StatusCreated, freeze, err)
}

func (h handler) cancelFreeze(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := h.server.RequireWorkspaceAdmin(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	var input struct {
		Reason string `json:"reason"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	reason, ok := freezeReason(input.Reason)
	if !ok {
		writeCode(w, http.StatusBadRequest, "invalid_request")
		return
	}
	id := r.PathValue("freeze")
	var boardID string
	err = h.db.Pool().QueryRow(ctx, `SELECT COALESCE(board_id::text,'') FROM release_freezes
		WHERE workspace_id=$1 AND id::text=$2`, workspace.ID, id).Scan(&boardID)
	if err == nil && boardID != "" {
		_, err = h.server.Board(ctx, boardID)
	}
	if err != nil {
		respond(w, http.StatusOK, nil, err)
		return
	}
	subject, _ := server.SubjectFromContext(ctx)
	var freeze governance.Freeze
	err = pgx.BeginFunc(ctx, h.db.Pool(), func(tx pgx.Tx) error {
		freeze, err = governance.ScanFreeze(tx.QueryRow(ctx, `UPDATE release_freezes
			SET cancelled_at=clock_timestamp(), cancelled_by=$2, cancel_reason=$3
			WHERE id::text=$1 AND cancelled_at IS NULL AND ends_at > clock_timestamp()
			RETURNING `+governance.FreezeFields, id, subject.ID, reason))
		if err != nil {
			return err
		}
		return recordFreeze(r, tx, workspace.ID, freeze, governance.FreezeCancelled, reason)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		server.WriteJSON(w, http.StatusConflict, map[string]string{
			"code": "freeze_not_cancellable", "message": "這段凍結期已結束或已取消。",
		})
		return
	}
	respond(w, http.StatusOK, freeze, err)
}

func freezeReason(value string) (string, bool) {
	value = strings.TrimSpace(value)
	return value, value != "" && utf8.RuneCountInString(value) <= freezeReasonLimit && !strings.ContainsRune(value, 0)
}

func recordFreeze(r *http.Request, tx pgx.Tx, workspaceID string, freeze governance.Freeze, action governance.Action, reason string) error {
	subject, _ := server.SubjectFromContext(r.Context())
	return governance.Record(r.Context(), tx, governance.Event{WorkspaceID: workspaceID, BoardID: freeze.BoardID,
		ActorID: subject.ID, Action: action, SubjectID: freeze.ID,
		Detail: map[string]any{"startsAt": freeze.StartsAt, "endsAt": freeze.EndsAt, "reason": reason}})
}
