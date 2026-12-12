package board

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/server"
	"husky/internal/store"
)

type handler struct {
	server *server.Server
	db     *store.Store
}

// Register mounts the board commands and read models on the authenticated API.
func Register(srv *server.Server, db *store.Store) {
	h := handler{server: srv, db: db}
	srv.Handle("GET /api/v1/boards/{id}", h.getBoard)
	srv.Handle("POST /api/v1/boards/{id}/releases", h.createRelease)
	srv.Handle("PUT /api/v1/releases/{id}/priority", h.putReleasePriority)
	srv.Handle("POST /api/v1/boards/{id}/cards/{card}/archive", h.archiveOrphan)
	srv.Handle("POST /api/v1/boards/{id}/cards/reextract-ticket-keys", h.reextractTicketKeys)
	srv.Handle("PATCH /api/v1/boards/{id}/cards/{card}", h.moveCard)
	srv.Handle("GET /api/v1/boards/{id}/runs", h.listRuns)
	srv.Handle("GET /api/v1/boards/{id}/runs/summary", h.runSummaries)
	srv.Handle("GET /api/v1/boards/{id}/runs/history", h.runHistory)
	srv.Handle("GET /api/v1/boards/{id}/environments/{env}/run-failure", h.environmentRunFailure)
	srv.Handle("GET /api/v1/runs/{id}", h.getRun)
	srv.Handle("GET /api/v1/workspaces/{id}/tickets/{key}", h.getTicket)
	for _, method := range []string{"GET ", "PUT "} {
		srv.Handle(method+"/api/v1/workspaces/{workspace}/settings", h.workspaceSettings)
		srv.Handle(method+"/api/v1/workspaces/{workspace}/tickets/{key}/metadata", h.ticketMetadata)
	}
	srv.Handle("GET /api/v1/boards/{id}/governance", h.getGovernance)
	srv.Handle("PUT /api/v1/boards/{id}/governance", h.putGovernance)
	srv.Handle("GET /api/v1/boards/{id}/governance/events", h.listGovernanceEvents)
	srv.Handle("GET /api/v1/workspaces/{id}/freezes", h.listFreezes)
	srv.Handle("POST /api/v1/workspaces/{id}/freezes", h.createFreeze)
	srv.Handle("POST /api/v1/workspaces/{id}/freezes/{freeze}/cancel", h.cancelFreeze)
	srv.Handle("GET /api/v1/boards/{id}/archives", h.listArchives)
	srv.Handle("GET /api/v1/boards/{id}/archives/page", h.listArchivePage)
	srv.Handle("GET /api/v1/boards/{id}/archives/{archiveId}", h.getArchive)
}

func (h handler) getBoard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	var response domain.Board
	err = pgx.BeginTxFunc(ctx, h.db.Pool(), snapshotRead, func(tx pgx.Tx) error {
		response, err = readBoard(ctx, tx, board)
		return err
	})
	if err != nil {
		respond(w, http.StatusOK, nil, err)
		return
	}
	server.WriteJSONWithETag(w, r, response)
}

func (h handler) createRelease(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	var request createReleaseRequest
	if !decodeBody(w, r, &request) {
		return
	}
	if !validReleaseKey(request.ReleaseKey) {
		writeCode(w, http.StatusBadRequest, "invalid_release_key")
		return
	}
	if request.configured() {
		if request.LineID == "" || request.StageID == "" || request.ReleaseStageID == "" || request.ExpectedRevision <= 0 {
			writeCode(w, http.StatusBadRequest, "invalid_release_scope")
			return
		}
		if err := h.server.RequireGlobalAdmin(ctx); err != nil {
			server.WriteError(w, err)
			return
		}
	}
	var response domain.Board
	err = pgx.BeginFunc(ctx, h.db.Pool(), func(tx pgx.Tx) error {
		if err := insertRelease(ctx, tx, board, request); err != nil {
			return err
		}
		response, err = readBoard(ctx, tx, board)
		return err
	})
	if errors.Is(err, errReleaseScope) {
		writeCode(w, http.StatusBadRequest, "invalid_release_scope")
		return
	}
	respond(w, http.StatusCreated, response, err)
}

func (h handler) moveCard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	var request domain.MoveCard
	if !decodeBody(w, r, &request) {
		return
	}
	if request.ExpectedRevision <= 0 || request.DestinationListID == "" {
		writeCode(w, http.StatusBadRequest, "invalid_card_move")
		return
	}
	if request.ExpectedRevision != board.Revision {
		respond(w, http.StatusOK, nil, revisionConflict{board.Revision})
		return
	}
	cardID := r.PathValue("card")
	scope, err := readMoveScope(ctx, h.db.Pool(), board, cardID, request.DestinationListID)
	if err != nil {
		respond(w, http.StatusOK, nil, err)
		return
	}
	if err := h.server.AuthorizeCardMove(ctx, scope); err != nil {
		server.WriteError(w, err)
		return
	}
	actor, ok := server.SubjectFromContext(ctx)
	if !ok {
		server.WriteError(w, server.ErrUnauthenticated)
		return
	}
	var response domain.Board
	err = pgx.BeginFunc(ctx, h.db.Pool(), func(tx pgx.Tx) error {
		if err := applyMove(ctx, tx, board, scope, actor.ID, request); err != nil {
			return err
		}
		response, err = readBoard(ctx, tx, board)
		return err
	})
	respond(w, http.StatusOK, response, err)
}

func (h handler) listRuns(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	runs, err := orchestration.NewQueries(h.db.Pool()).ListRuns(ctx, board.ID)
	respond(w, http.StatusOK, runs, err)
}

func (h handler) getRun(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runID := r.PathValue("id")
	runs := orchestration.NewQueries(h.db.Pool())
	boardID, err := runs.RunBoardID(ctx, runID)
	if err != nil {
		respond(w, http.StatusOK, nil, err)
		return
	}
	board, err := h.server.Board(ctx, boardID)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	run, err := runs.GetRun(ctx, board.ID, runID)
	respond(w, http.StatusOK, run, err)
}

func (h handler) getTicket(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	boards, err := h.server.VisibleBoards(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	var entries []ticketEntry
	err = pgx.BeginTxFunc(ctx, h.db.Pool(), snapshotRead, func(tx pgx.Tx) error {
		entries, err = readTicket(ctx, tx, boards, r.PathValue("key"))
		return err
	})
	respond(w, http.StatusOK, entries, err)
}

func (h handler) listArchives(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	archives, err := readArchives(ctx, h.db.Pool(), board.ID)
	respond(w, http.StatusOK, archives, err)
}

func decodeBody(w http.ResponseWriter, r *http.Request, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := decoder.Decode(value); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeCode(w, http.StatusBadRequest, "invalid_json")
		return false
	}
	return true
}

func writeCode(w http.ResponseWriter, status int, code string) {
	server.WriteJSON(w, status, map[string]string{"code": code})
}

func respond(w http.ResponseWriter, status int, result any, err error) {
	var conflict revisionConflict
	switch {
	case err == nil:
		server.WriteJSON(w, status, result)
	case errors.As(err, &conflict):
		server.WriteJSON(w, http.StatusConflict, map[string]any{
			"code": "revision_conflict", "currentRevision": conflict.current,
		})
	case errors.Is(err, errReleaseArchived):
		writeCode(w, http.StatusConflict, "release_archived")
	case errors.Is(err, errReleaseExists):
		writeCode(w, http.StatusConflict, "release_exists")
	case errors.Is(err, errInvalidPosition):
		writeCode(w, http.StatusBadRequest, "invalid_card_position")
	case errors.Is(err, pgx.ErrNoRows):
		server.WriteError(w, store.ErrNotFound)
	default:
		server.WriteError(w, err)
	}
}
