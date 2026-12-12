package release

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"husky/internal/server"
	"husky/internal/store"
)

type routes struct {
	server *server.Server
	state  *Store
}

func RegisterRoutes(srv *server.Server, state *Store) {
	h := routes{server: srv, state: state}
	srv.Handle("GET /api/v1/releases/{id}/candidates", h.candidates)
	srv.Handle("GET /api/v1/releases/{id}/legacy-candidates", h.legacyCandidates)
	srv.Handle("POST /api/v1/releases/{id}/approvals", h.approve)
	srv.Handle("POST /api/v1/releases/{id}/publish", h.publish)
	srv.Handle("GET /api/v1/publishes/{id}", h.getPublish)
	srv.Handle("POST /api/v1/publishes/{id}/abandon", h.abandon)
	srv.Handle("POST /api/v1/rollbacks/{rollback}/abandon", h.abandonRollback)
	srv.Handle("GET /api/v1/boards/{id}/rollback-versions", h.rollbackVersions)
	srv.Handle("GET /api/v1/boards/{id}/rollbacks", h.rollbackHistory)
	srv.Handle("POST /api/v1/boards/{id}/rollbacks", h.createRollback)
	srv.Handle("GET /api/v1/boards/{id}/rollbacks/{rollbackId}", h.getRollback)
	srv.Handle("POST /api/v1/boards/{id}/rollbacks/{rollbackId}/retry", h.retryRollback)
}

func (h routes) candidates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	listID := r.PathValue("id")
	boardID, err := h.state.boardOfRelease(ctx, listID)
	if err == nil {
		_, err = h.server.Board(ctx, boardID)
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	view, err := h.state.configuredCandidates(ctx, boardID, listID)
	if err != nil {
		writeCommandError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, view)
}

func (h routes) legacyCandidates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	listID := r.PathValue("id")
	boardID, err := h.state.boardOfRelease(ctx, listID)
	if err == nil {
		_, err = h.server.Board(ctx, boardID)
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	view, err := h.state.legacyCandidates(ctx, boardID, listID)
	if err != nil {
		writeCommandError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, view)
}

func (h routes) releaseScope(r *http.Request) (boardID, listID, actor string, err error) {
	ctx := r.Context()
	listID = r.PathValue("id")
	boardID, err = h.state.boardOfRelease(ctx, listID)
	if err != nil {
		return "", "", "", err
	}
	if _, err := h.server.Board(ctx, boardID); err != nil {
		return "", "", "", err
	}
	if err := h.server.RequireGlobalAdmin(ctx); err != nil {
		return "", "", "", err
	}
	subject, _ := server.SubjectFromContext(ctx)
	return boardID, listID, subject.ID, nil
}

func (h routes) approve(w http.ResponseWriter, r *http.Request) {
	boardID, listID, actor, err := h.releaseScope(r)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	selection, err := server.ReadJSON[Selection](w, r)
	if err == nil {
		err = selection.validate()
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	approval, err := h.state.approve(r.Context(), boardID, listID, actor, selection)
	if err != nil {
		writeCommandError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusCreated, approval)
}

func (h routes) publish(w http.ResponseWriter, r *http.Request) {
	boardID, listID, actor, err := h.releaseScope(r)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	request, err := server.ReadJSON[PublishRequest](w, r)
	if err == nil {
		err = request.Selection.validate()
	}
	if err == nil && request.ApprovalID != "" && !resourceID.MatchString(request.ApprovalID) {
		err = fmt.Errorf("%w: invalid approvalId", store.ErrInvalid)
	}
	if ack := request.RollbackAcknowledgement; err == nil && ack != nil {
		ack.HoldID, ack.Note = strings.ToLower(ack.HoldID), strings.TrimSpace(ack.Note)
		if !resourceID.MatchString(ack.HoldID) || !validText(ack.Note, maxRollbackReason) {
			err = fmt.Errorf("%w: rollbackAcknowledgement requires holdId and a note of at most %d characters", store.ErrInvalid, maxRollbackReason)
		}
	}
	if err == nil && request.FreezeOverride != nil {
		reason := strings.TrimSpace(request.FreezeOverride.Reason)
		request.FreezeOverride.Reason = reason
		if reason == "" || utf8.RuneCountInString(reason) > 500 || strings.ContainsRune(reason, 0) {
			err = fmt.Errorf("%w: freezeOverride.reason must be 1-500 characters", store.ErrInvalid)
		}
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	request.ApprovalID = strings.ToLower(request.ApprovalID)
	published, err := h.state.publish(r.Context(), boardID, listID, actor, request, h.server.SecondApproverForced())
	if err != nil {
		writeCommandError(w, err)
		return
	}
	w.Header().Set("Location", "/api/v1/publishes/"+published.ID)
	server.WriteJSON(w, http.StatusAccepted, published)
}

func (h routes) getPublish(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	published, err := h.state.readPublish(ctx, r.PathValue("id"))
	if err == nil {
		_, err = h.server.Board(ctx, published.BoardID)
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, published)
}

func (s Selection) validate() error {
	if strings.TrimSpace(s.RunID) == "" || len(s.RunID) > 512 || strings.TrimSpace(s.ArtifactID) == "" || len(s.ArtifactID) > 512 {
		return fmt.Errorf("%w: runId and artifactId are required", store.ErrInvalid)
	}
	if strings.ContainsRune(s.RunID, 0) || strings.ContainsRune(s.ArtifactID, 0) {
		return fmt.Errorf("%w: invalid runId or artifactId", store.ErrInvalid)
	}
	return nil
}

func writeCommandError(w http.ResponseWriter, err error) {
	var frozen *frozenError
	if errors.As(err, &frozen) {
		server.WriteJSON(w, http.StatusConflict, frozen.response())
		return
	}
	var held *heldError
	if errors.As(err, &held) {
		server.WriteJSON(w, http.StatusConflict, held.response())
		return
	}
	var issue *problem
	if !errors.As(err, &issue) {
		server.WriteError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusConflict, struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}{issue.Code, issue.Reason})
}
