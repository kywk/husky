package board

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/governance"
	"husky/internal/server"
	"husky/internal/store"
)

var errReleaseArchived = errors.New("release is archived")

// putReleasePriority 只改變佇列順序，不更動列表修訂版，既有候選與核准維持有效。
func (h handler) putReleasePriority(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	listID := r.PathValue("id")
	var boardID string
	err := h.db.Pool().QueryRow(ctx, `SELECT board_id::text FROM board_lists WHERE id::text=$1 AND kind='release'`, listID).Scan(&boardID)
	if err != nil {
		respond(w, http.StatusOK, nil, err)
		return
	}
	board, err := h.server.Board(ctx, boardID)
	if err == nil {
		// 插隊影響其他批次，權限與核准、發版相同。
		err = h.server.RequireGlobalAdmin(ctx)
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	var input struct {
		ExpectedRevision domain.Revision        `json:"expectedRevision"`
		Priority         domain.ReleasePriority `json:"priority"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	if input.ExpectedRevision <= 0 || (input.Priority != domain.PriorityNormal && input.Priority != domain.PriorityHotfix) {
		writeCode(w, http.StatusBadRequest, "invalid_request")
		return
	}
	subject, _ := server.SubjectFromContext(ctx)
	var response domain.Board
	err = pgx.BeginFunc(ctx, h.db.Pool(), func(tx pgx.Tx) error {
		if err := setReleasePriority(ctx, tx, board, listID, subject.ID, input.ExpectedRevision, input.Priority); err != nil {
			return err
		}
		response, err = readBoard(ctx, tx, board)
		return err
	})
	if errors.Is(err, store.ErrReleasePublishing) {
		writeCode(w, http.StatusConflict, "release_publishing")
		return
	}
	respond(w, http.StatusOK, response, err)
}

func setReleasePriority(ctx context.Context, tx pgx.Tx, board store.Board, listID, actor string,
	expected domain.Revision, priority domain.ReleasePriority) error {
	// 與發版指令鎖同一列，優先權不會在建立發版工作的途中改變。
	revision, err := lockRevision(ctx, tx, board)
	if err != nil {
		return err
	}
	var releaseKey string
	var current domain.ReleasePriority
	var archived, publishing bool
	err = tx.QueryRow(ctx, `SELECT release_key, priority, archived_at IS NOT NULL,
		       EXISTS (SELECT 1 FROM release_publish_jobs j WHERE j.board_id=l.board_id AND j.list_id=l.id
		               AND j.phase NOT IN ('complete','revalidation_required','abandoned'))
		FROM board_lists l WHERE l.board_id=$1 AND l.id=$2`, board.ID, listID).Scan(&releaseKey, &current, &archived, &publishing)
	switch {
	case err != nil:
		return err
	case archived:
		return errReleaseArchived
	case publishing:
		return store.ErrReleasePublishing
	case revision != expected:
		return revisionConflict{revision}
	case current == priority:
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE board_lists SET priority=$3 WHERE board_id=$1 AND id=$2`, board.ID, listID, priority); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE boards SET revision = revision + 1 WHERE id = $1`, board.ID); err != nil {
		return err
	}
	return governance.Record(ctx, tx, governance.Event{BoardID: board.ID, ActorID: actor,
		Action: governance.ReleasePriorityUpdated, SubjectID: listID,
		Detail: map[string]any{"releaseKey": releaseKey, "releaseListId": listID, "priority": priority}})
}
