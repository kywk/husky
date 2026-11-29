package orchestration

import (
	"net/http"
	"time"

	"husky/internal/domain"
	"husky/internal/server"
)

type lineRoutes struct {
	server *server.Server
	store  *Store
}

func registerLineRoutes(srv *server.Server, operations *Store) {
	h := lineRoutes{server: srv, store: operations}
	const path = "/api/v1/boards/{boardID}/deployment-lines"
	srv.Handle("GET "+path+"/runs", h.listRuns)
	srv.Handle("GET "+path+"/runs/{runID}", h.getRun)
	srv.Handle("GET "+path+"/targets/{targetID}/runtime", h.getTarget)
	srv.Handle("POST "+path+"/candidates/{candidateID}/deployments", h.deployCandidate)
	srv.Handle("POST "+path+"/runs/{runID}/retry", h.retry)
}

func (h lineRoutes) listRuns(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	boardID := r.PathValue("boardID")
	if _, err := h.server.Board(ctx, boardID); err != nil {
		writeCommandError(w, err)
		return
	}
	query := r.URL.Query()
	runs, err := h.store.ListLineRuns(ctx, boardID, LineRunFilter{LineID: query.Get("lineId"), StageID: query.Get("stageId"),
		TargetID: query.Get("targetId"), ReleaseListID: query.Get("releaseListId"), CardID: query.Get("cardId")})
	if err != nil {
		writeCommandError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, runs)
}

func (h lineRoutes) getRun(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	boardID := r.PathValue("boardID")
	if _, err := h.server.Board(ctx, boardID); err != nil {
		writeCommandError(w, err)
		return
	}
	run, err := h.store.GetRun(ctx, boardID, r.PathValue("runID"))
	if err != nil {
		writeCommandError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, run)
}

func (h lineRoutes) getTarget(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	boardID := r.PathValue("boardID")
	if _, err := h.server.Board(ctx, boardID); err != nil {
		writeCommandError(w, err)
		return
	}
	target, err := h.store.TargetRuntime(ctx, boardID, r.PathValue("targetID"))
	if err != nil {
		writeCommandError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, target)
}

func (h lineRoutes) deployCandidate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	boardID := r.PathValue("boardID")
	if err := authorizeOperation(ctx, h.server, boardID); err != nil {
		writeCommandError(w, err)
		return
	}
	request, err := server.ReadJSON[fanoutRequest](w, r)
	if err == nil {
		err = request.validate()
	}
	if err != nil {
		writeCommandError(w, err)
		return
	}
	runs, err := h.store.fanout(ctx, boardID, r.PathValue("candidateID"), request, dbTime(time.Now()))
	if err != nil {
		writeCommandError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusAccepted, struct {
		Runs []domain.Run `json:"runs"`
	}{runs})
}

func (h lineRoutes) retry(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	boardID := r.PathValue("boardID")
	if err := authorizeOperation(ctx, h.server, boardID); err != nil {
		writeCommandError(w, err)
		return
	}
	if err := h.store.RetryRun(ctx, boardID, r.PathValue("runID"), time.Now()); err != nil {
		writeCommandError(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
