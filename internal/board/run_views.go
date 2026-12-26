package board

import (
	"errors"
	"net/http"
	"strconv"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/server"
)

type runSummaryResponse struct {
	BoardID string                         `json:"boardId"`
	Lists   []orchestration.ListRunSummary `json:"lists"`
}

type environmentFailureResponse struct {
	BoardID     string                            `json:"boardId"`
	Environment domain.Environment                `json:"environment"`
	Failure     *orchestration.EnvironmentFailure `json:"failure,omitempty"`
}

func (h handler) runSummaries(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	lists, err := orchestration.NewQueries(h.db.Pool()).ListRunSummaries(ctx, board.ID)
	if err != nil {
		respond(w, http.StatusOK, nil, err)
		return
	}
	server.WriteJSONWithETag(w, r, runSummaryResponse{board.ID, lists})
}

func (h handler) runHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	params := r.URL.Query()
	limit := orchestration.RunHistoryPageSize
	if params.Has("limit") {
		limit, err = strconv.Atoi(params.Get("limit"))
		if err != nil || limit < 1 || limit > orchestration.RunHistoryMaxPageSize {
			writeCode(w, http.StatusBadRequest, "invalid_limit")
			return
		}
	}
	page, err := orchestration.NewQueries(h.db.Pool()).RunHistoryForTarget(ctx, board.ID, params.Get("targetId"), params.Get("cursor"), limit)
	if errors.Is(err, orchestration.ErrInvalidHistoryCursor) {
		writeCode(w, http.StatusBadRequest, "invalid_cursor")
		return
	}
	respond(w, http.StatusOK, page, err)
}

func (h handler) environmentRunFailure(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	env := domain.Environment(r.PathValue("env"))
	switch env {
	case domain.EnvDEV, domain.EnvSIT, domain.EnvUAT:
	default:
		writeCode(w, http.StatusBadRequest, "invalid_environment")
		return
	}
	failure, err := orchestration.NewQueries(h.db.Pool()).LatestLegacyEnvironmentFailure(ctx, board.ID, env)
	respond(w, http.StatusOK, environmentFailureResponse{board.ID, env, failure}, err)
}
