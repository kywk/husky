package release

import (
	"errors"
	"net/http"

	"husky/internal/server"
)

// rollbackScope 驗證看板可讀；write 另要求與發版相同的權限。
func (h routes) rollbackScope(r *http.Request, write bool) (boardID, actor string, err error) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err == nil && write {
		err = h.server.RequireGlobalAdmin(ctx)
	}
	subject, _ := server.SubjectFromContext(ctx)
	return board.ID, subject.ID, err
}

func (h routes) rollbackVersions(w http.ResponseWriter, r *http.Request) {
	boardID, _, err := h.rollbackScope(r, false)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	versions, err := h.state.rollbackVersions(r.Context(), boardID, r.URL.Query().Get("cursor"))
	writeRollback(w, http.StatusOK, versions, err)
}

func (h routes) rollbackHistory(w http.ResponseWriter, r *http.Request) {
	boardID, _, err := h.rollbackScope(r, false)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	page, err := h.state.rollbackHistory(r.Context(), boardID, r.URL.Query().Get("cursor"))
	writeRollback(w, http.StatusOK, page, err)
}

func (h routes) getRollback(w http.ResponseWriter, r *http.Request) {
	boardID, _, err := h.rollbackScope(r, false)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	found, err := h.state.readRollback(r.Context(), h.state.db.Pool(), boardID, r.PathValue("rollbackId"))
	writeRollback(w, http.StatusOK, found, err)
}

func (h routes) createRollback(w http.ResponseWriter, r *http.Request) {
	boardID, actor, err := h.rollbackScope(r, true)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	request, err := server.ReadJSON[RollbackRequest](w, r)
	if err == nil {
		err = request.validate()
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	created, err := h.state.createRollback(r.Context(), boardID, actor, request)
	if err == nil {
		w.Header().Set("Location", "/api/v1/boards/"+boardID+"/rollbacks/"+created.ID)
	}
	writeRollback(w, http.StatusAccepted, created, err)
}

func (h routes) retryRollback(w http.ResponseWriter, r *http.Request) {
	boardID, actor, err := h.rollbackScope(r, true)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	retried, err := h.state.retryRollback(r.Context(), boardID, r.PathValue("rollbackId"), actor)
	writeRollback(w, http.StatusAccepted, retried, err)
}

func writeRollback(w http.ResponseWriter, status int, value any, err error) {
	var issue *problem
	switch {
	case err == nil:
		server.WriteJSON(w, status, value)
	case errors.As(err, &issue) && issue.Code == "invalid_cursor":
		server.WriteJSON(w, http.StatusBadRequest, map[string]string{"code": issue.Code, "message": issue.Reason})
	default:
		writeCommandError(w, err)
	}
}

func (h routes) abandonRollback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("rollback")
	boardID, err := h.state.boardOfRollback(ctx, id)
	if err == nil {
		_, err = h.server.Board(ctx, boardID)
	}
	if err == nil {
		err = h.server.RequireGlobalAdmin(ctx)
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	request, err := server.ReadJSON[abandonRequest](w, r)
	if err == nil {
		err = request.validate()
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	subject, _ := server.SubjectFromContext(ctx)
	abandoned, err := h.state.abandonRollback(ctx, boardID, id, subject.ID, request.Reason)
	writeRollback(w, http.StatusOK, abandoned, err)
}
