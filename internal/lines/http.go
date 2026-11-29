package lines

import (
	"errors"
	"net/http"

	"husky/internal/domain"
	"husky/internal/server"
	"husky/internal/store"
)

type handler struct {
	server *server.Server
	lines  lineStore
}

// RegisterRoutes mounts deployment-line reads and CAS mutations on the API.
func RegisterRoutes(srv *server.Server, db *store.Store) {
	h := handler{server: srv, lines: lineStore{pool: db.Pool()}}
	srv.Handle("GET /api/v1/boards/{boardID}/lines", h.get)
	srv.Handle("PUT /api/v1/boards/{boardID}/lines", h.put)
	srv.Handle("PATCH /api/v1/boards/{boardID}/lines/assignments", h.patch)
}

func (h handler) get(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("boardID"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	view, err := h.lines.get(ctx, board)
	respond(w, view, err)
}

func (h handler) put(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("boardID"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	actor, _ := server.SubjectFromContext(ctx)
	if !actor.DevelopmentAdmin {
		server.WriteError(w, server.ErrForbidden)
		return
	}
	request, err := server.ReadJSON[configRequest](w, r)
	if err == nil && request.ExpectedRevision <= 0 {
		err = invalid("expectedRevision must be positive")
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	view, err := h.lines.replaceConfig(ctx, board, request)
	respond(w, view, err)
}

func (h handler) patch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("boardID"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	request, err := server.ReadJSON[assignmentRequest](w, r)
	if err == nil {
		err = request.validate()
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	plan, err := h.lines.planAssignmentChange(ctx, board, request)
	if err != nil {
		respond(w, View{}, err)
		return
	}
	for _, scope := range plan.scopes {
		if err := h.server.AuthorizeCardMove(ctx, scope); err != nil {
			server.WriteError(w, err)
			return
		}
	}
	actor, _ := server.SubjectFromContext(ctx)
	view, err := h.lines.applyAssignmentChange(ctx, board, plan, actor.ID)
	respond(w, view, err)
}

// WriteConfigError preserves the deployment-line mutation error contract for composed operations.
func WriteConfigError(w http.ResponseWriter, err error) { respond(w, View{}, err) }

func respond(w http.ResponseWriter, view View, err error) {
	var stale revisionConflict
	switch {
	case err == nil:
		server.WriteJSON(w, http.StatusOK, view)
	case errors.As(err, &stale):
		server.WriteJSON(w, http.StatusConflict, struct {
			Code            string          `json:"code"`
			CurrentRevision domain.Revision `json:"currentRevision"`
		}{"revision_conflict", stale.current})
	case errors.Is(err, errStageInUse):
		server.WriteJSON(w, http.StatusConflict, map[string]string{"code": "stage_in_use"})
	default:
		server.WriteError(w, err)
	}
}
