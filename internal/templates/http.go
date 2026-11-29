package templates

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"husky/internal/lines"
	"husky/internal/server"
	"husky/internal/store"
)

type handler struct {
	server *server.Server
	store  templateStore
}

func RegisterRoutes(srv *server.Server, db *store.Store) {
	h := handler{server: srv, store: templateStore{db.Pool()}}
	const workspacePath = "/api/v1/workspaces/{workspaceID}/deployment-templates"
	const boardPath = "/api/v1/boards/{boardID}/deployment-template"
	srv.Handle("GET "+workspacePath, h.list)
	srv.Handle("POST "+workspacePath, h.create)
	srv.Handle("PUT "+workspacePath+"/default", h.setDefault)
	srv.Handle("PUT "+workspacePath+"/{templateID}", h.update)
	srv.Handle("GET "+workspacePath+"/{templateID}/versions", h.history)
	srv.Handle("GET "+boardPath, h.boardState)
	srv.Handle("POST "+boardPath, h.apply)
	srv.SetBoardConnector(func(ctx context.Context, workspaceID, name string, gitlab store.GitLabBinding, patch store.SettingsPatch, skip bool) (store.Board, error) {
		actor, _ := server.SubjectFromContext(ctx)
		return h.store.connectBoard(ctx, workspaceID, name, gitlab, patch, skip, actor.ID)
	})
}

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := h.server.RequireWorkspaceAdmin(ctx, r.PathValue("workspaceID"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	result, err := h.store.list(ctx, workspace.ID)
	respond(w, http.StatusOK, result, err)
}

func (h handler) history(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := h.server.RequireWorkspaceAdmin(ctx, r.PathValue("workspaceID"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	versions, err := h.store.history(ctx, workspace.ID, r.PathValue("templateID"))
	respond(w, http.StatusOK, versions, err)
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := h.server.RequireWorkspaceAdmin(ctx, r.PathValue("workspaceID"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	draft, err := server.ReadJSON[Draft](w, r)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	actor, _ := server.SubjectFromContext(ctx)
	version, err := h.store.create(ctx, workspace.ID, actor.ID, draft)
	respond(w, http.StatusCreated, version, err)
}

func (h handler) update(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := h.server.RequireWorkspaceAdmin(ctx, r.PathValue("workspaceID"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	request, err := server.ReadJSON[updateRequest](w, r)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	actor, _ := server.SubjectFromContext(ctx)
	version, err := h.store.update(ctx, workspace.ID, r.PathValue("templateID"), actor.ID, request)
	respond(w, http.StatusOK, version, err)
}

func (h handler) setDefault(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := h.server.RequireWorkspaceAdmin(ctx, r.PathValue("workspaceID"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	request, err := server.ReadJSON[struct {
		TemplateID json.RawMessage `json:"templateId"`
	}](w, r)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	var templateID *string
	if err := json.Unmarshal(request.TemplateID, &templateID); err != nil {
		server.WriteError(w, invalid("templateId must be a template ID or null"))
		return
	}
	if err := h.store.setDefault(ctx, workspace.ID, templateID); err != nil {
		server.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) boardState(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.authorizeBoard(ctx, r.PathValue("boardID"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	state, err := readBoardState(ctx, h.store.pool, board)
	respond(w, http.StatusOK, state, err)
}

func (h handler) apply(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.authorizeBoard(ctx, r.PathValue("boardID"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	request, err := server.ReadJSON[applyRequest](w, r)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	actor, _ := server.SubjectFromContext(ctx)
	state, err := h.store.apply(ctx, board, request, actor.ID)
	respond(w, http.StatusOK, state, err)
}

func (h handler) authorizeBoard(ctx context.Context, boardID string) (store.Board, error) {
	board, err := h.server.Board(ctx, boardID)
	if err != nil {
		return store.Board{}, err
	}
	_, err = h.server.RequireWorkspaceAdmin(ctx, board.WorkspaceID)
	return board, err
}

func respond(w http.ResponseWriter, status int, value any, err error) {
	var stale versionConflict
	switch {
	case err == nil:
		server.WriteJSON(w, status, value)
	case errors.As(err, &stale):
		server.WriteJSON(w, http.StatusConflict, struct {
			Code           string `json:"code"`
			CurrentVersion int64  `json:"currentVersion"`
		}{"version_conflict", stale.CurrentVersion})
	default:
		lines.WriteConfigError(w, err)
	}
}
