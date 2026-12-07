package webhooks

import (
	"errors"
	"net/http"
	"os"
	"strconv"

	"husky/internal/server"
	"husky/internal/store"
)

type handler struct {
	ledger registry
	policy outboundPolicy
}

func RegisterRoutes(srv *server.Server, db *store.Store) error {
	policy, err := readPolicy(os.Getenv)
	if err != nil {
		return err
	}
	h := handler{ledger: registry{pool: db.Pool()}, policy: policy}
	h.mount(srv)
	return nil
}

func (h handler) mount(srv *server.Server) {
	const prefix = "/api/v1/boards/{boardID}/deployment-lines/targets/{targetID}/webhooks"
	register := func(method, suffix string, handle func(http.ResponseWriter, *http.Request, scope)) {
		srv.Handle(method+" "+prefix+suffix, func(w http.ResponseWriter, r *http.Request) {
			board, err := srv.RequireBoardAdmin(r.Context(), r.PathValue("boardID"))
			if err == nil {
				target := scope{boardID: board.ID, targetID: r.PathValue("targetID"), workspaceID: board.WorkspaceID}
				_, err = targetEnvironment(r.Context(), h.ledger.pool, target)
				if err == nil {
					handle(w, r, target)
					return
				}
			}
			server.WriteError(w, err)
		})
	}
	register("GET", "", h.list)
	register("POST", "", h.create)
	register("PUT", "/{endpointID}", h.update)
	register("DELETE", "/{endpointID}", h.remove)
	register("GET", "/{endpointID}/deliveries", h.deliveries)
	register("POST", "/{endpointID}/deliveries/{deliveryID}/retry", h.retry)
}

type endpointList struct {
	BoardID  string     `json:"boardId"`
	TargetID string     `json:"targetId"`
	Items    []endpoint `json:"items"`
}

func (h handler) list(w http.ResponseWriter, r *http.Request, target scope) {
	raw := r.URL.Query().Get("includeDeleted")
	if raw != "" && raw != "true" && raw != "false" {
		server.WriteError(w, invalid("includeDeleted 必須為 true 或 false。"))
		return
	}
	items, err := h.ledger.list(r.Context(), target, raw == "true")
	respond(w, http.StatusOK, endpointList{target.boardID, target.targetID, items}, err)
}

func (h handler) create(w http.ResponseWriter, r *http.Request, target scope) {
	input, err := server.ReadJSON[endpointInput](w, r)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	v, err := h.policy.validate(r.Context(), input, endpointVersion{})
	if err != nil {
		server.WriteError(w, err)
		return
	}
	item, err := h.ledger.create(r.Context(), target, v)
	respond(w, http.StatusCreated, item, err)
}

func (h handler) update(w http.ResponseWriter, r *http.Request, target scope) {
	type updateRequest struct {
		endpointInput
		ExpectedRevision int64 `json:"expectedRevision"`
	}
	input, err := server.ReadJSON[updateRequest](w, r)
	if err == nil && input.ExpectedRevision <= 0 {
		err = invalid("expectedRevision 必須為正整數。")
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	ctx := r.Context()
	current, err := getEndpoint(ctx, h.ledger.pool, target, r.PathValue("endpointID"), false)
	if err == nil && current.Revision != input.ExpectedRevision {
		err = revisionConflict{current.Revision}
	}
	if err != nil {
		respond(w, http.StatusOK, nil, err)
		return
	}
	v, err := h.policy.validate(ctx, input.endpointInput, current)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	item, err := h.ledger.update(ctx, target, v)
	respond(w, http.StatusOK, item, err)
}

func (h handler) remove(w http.ResponseWriter, r *http.Request, target scope) {
	expected, err := strconv.ParseInt(r.URL.Query().Get("expectedRevision"), 10, 64)
	if err != nil || expected <= 0 {
		server.WriteError(w, invalid("expectedRevision 必須為正整數。"))
		return
	}
	respond(w, http.StatusNoContent, nil, h.ledger.remove(r.Context(), target, r.PathValue("endpointID"), expected))
}

func (h handler) deliveries(w http.ResponseWriter, r *http.Request, target scope) {
	query := r.URL.Query()
	subject, _ := server.SubjectFromContext(r.Context())
	page, err := h.ledger.deliveries(r.Context(), target, r.PathValue("endpointID"), subject.ID, query.Get("limit"), query.Get("cursor"))
	respond(w, http.StatusOK, page, err)
}

func (h handler) retry(w http.ResponseWriter, r *http.Request, target scope) {
	item, err := h.ledger.retry(r.Context(), target, r.PathValue("endpointID"), r.PathValue("deliveryID"))
	respond(w, http.StatusAccepted, item, err)
}

func respond(w http.ResponseWriter, status int, value any, err error) {
	var conflict revisionConflict
	switch {
	case err == nil && status == http.StatusNoContent:
		w.WriteHeader(status)
	case err == nil:
		server.WriteJSON(w, status, value)
	case errors.As(err, &conflict):
		server.WriteJSON(w, http.StatusConflict, struct {
			Code            string `json:"code"`
			CurrentRevision int64  `json:"currentRevision"`
		}{"revision_conflict", conflict.current})
	case errors.Is(err, errNotRetryable):
		server.WriteJSON(w, http.StatusConflict, map[string]string{"code": "delivery_not_retryable"})
	case errors.Is(err, errInvalidCursor):
		server.WriteJSON(w, http.StatusBadRequest, map[string]string{"code": "invalid_cursor", "message": "投遞紀錄的分頁游標無效。"})
	case errors.Is(err, errInvalidLimit):
		server.WriteJSON(w, http.StatusBadRequest, map[string]string{"code": "invalid_limit", "message": "limit 必須介於 1 至 100。"})
	default:
		server.WriteError(w, err)
	}
}
