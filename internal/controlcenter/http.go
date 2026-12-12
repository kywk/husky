package controlcenter

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"husky/internal/server"
	"husky/internal/store"
)

type handler struct {
	server *server.Server
	pool   *pgxpool.Pool
}

func RegisterRoutes(srv *server.Server, db *store.Store) {
	handler{srv, db.Pool()}.registerRoutes()
}

func (h handler) registerRoutes() {
	h.server.Handle("GET /api/v1/workspaces/{workspace}/overview", h.overview)
	h.server.Handle("GET /api/v1/workspaces/{workspace}/overview/boards/{board}/cells/{column}/tickets", h.cellTickets)
	h.server.Handle("GET /api/v1/workspaces/{workspace}/tickets", h.ticketIndex)
	h.server.Handle("GET /api/v1/releases/{id}/related-services", h.relatedServices)
}

type apiProblem struct {
	status int
	code   string
}

func (e apiProblem) Error() string { return e.code }

var (
	invalidLimit         = apiProblem{http.StatusBadRequest, "invalid_limit"}
	invalidCursor        = apiProblem{http.StatusBadRequest, "invalid_cursor"}
	invalidSnapshot      = apiProblem{http.StatusBadRequest, "invalid_snapshot"}
	snapshotScopeChanged = apiProblem{http.StatusConflict, "snapshot_scope_changed"}
	evidenceUnavailable  = apiProblem{http.StatusConflict, "evidence_unavailable"}
	snapshotExpired      = apiProblem{http.StatusGone, "snapshot_expired"}
)

func respond(w http.ResponseWriter, value any, err error) {
	var problem apiProblem
	switch {
	case err == nil:
		server.WriteJSON(w, http.StatusOK, value)
	case errors.As(err, &problem):
		server.WriteJSON(w, problem.status, struct {
			Code string `json:"code"`
		}{problem.code})
	default:
		server.WriteError(w, err)
	}
}

func (h handler) authorize(ctx context.Context, workspace, endpoint string) (snapshotScope, error) {
	boards, err := h.server.VisibleBoards(ctx, workspace)
	if err != nil {
		return snapshotScope{}, err
	}
	ids := make([]string, 0, len(boards))
	for _, board := range boards {
		ids = append(ids, board.ID)
	}
	slices.Sort(ids)
	subject, _ := server.SubjectFromContext(ctx)
	return snapshotScope{workspace: strings.ToLower(workspace), subject: subject.ID, endpoint: endpoint, boards: ids}, nil
}

var matrixTransaction = pgx.TxOptions{IsoLevel: pgx.RepeatableRead}
var pageTransaction = pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}

func (h handler) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope, err := h.authorize(ctx, r.PathValue("workspace"), "overview")
	if err != nil {
		respond(w, nil, err)
		return
	}
	var result Overview
	err = pgx.BeginTxFunc(ctx, h.pool, matrixTransaction, func(tx pgx.Tx) error {
		m, err := readMatrix(ctx, tx, scope.workspace, scope.boards)
		if err != nil {
			return err
		}
		result.Warnings, err = readWarnings(ctx, tx, scope.boards)
		if err != nil {
			return err
		}
		for i := range result.Warnings {
			warning := &result.Warnings[i]
			warning.TicketFields = m.metadata[warning.TicketKey].TicketFields
		}
		tickets, local := m.overviewTickets()
		rows, contents := m.overviewRows(local)
		snapshot, err := createSnapshot(ctx, tx, scope, m.columns, false, contents)
		result.Snapshot, result.Rows = snapshot.Snapshot, rows
		result.Totals = Totals{Boards: len(m.boards), Tickets: tickets}
		return err
	})
	respond(w, result, err)
}

func (h handler) cellTickets(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope, err := h.authorize(ctx, r.PathValue("workspace"), "overview")
	if err != nil {
		respond(w, nil, err)
		return
	}
	board := strings.ToLower(r.PathValue("board"))
	if !slices.Contains(scope.boards, board) {
		respond(w, nil, store.ErrNotFound)
		return
	}
	params := r.URL.Query()
	token := params.Get("snapshotId")
	if token == "" || len(params["snapshotId"]) != 1 {
		respond(w, nil, invalidSnapshot)
		return
	}
	if params.Has("targetId") && (params.Get("targetId") == "" || len(params["targetId"]) != 1) {
		respond(w, nil, store.ErrNotFound)
		return
	}
	cell := CellPage{WorkspaceID: scope.workspace, BoardID: board, ColumnID: r.PathValue("column"),
		TargetID: params.Get("targetId"), SnapshotID: token}
	err = pgx.BeginTxFunc(ctx, h.pool, pageTransaction, func(tx pgx.Tx) error {
		snapshot, err := loadSnapshot(ctx, tx, scope, token)
		if err != nil {
			return err
		}
		resource := cellScope(cell.BoardID, cell.ColumnID, cell.TargetID)
		cell.TotalTickets, err = readScopeCount(ctx, tx, snapshot, resource)
		if err != nil {
			return err
		}
		limit, cursor, err := pageParameters(params)
		if err != nil {
			return err
		}
		cell.Items, cell.NextCursor, err = readSnapshotPage[TicketRef](ctx, tx, snapshot, resource, cursor, limit)
		return err
	})
	respond(w, cell, err)
}

func (h handler) ticketIndex(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope, err := h.authorize(ctx, r.PathValue("workspace"), "tickets")
	if err != nil {
		respond(w, nil, err)
		return
	}
	params := r.URL.Query()
	different := params.Get("differentOnly")
	if params.Has("differentOnly") && (len(params["differentOnly"]) != 1 || (different != "true" && different != "false")) {
		respond(w, nil, store.ErrInvalid)
		return
	}
	differentOnly := different == "true"
	if params.Has("snapshotId") {
		if params.Get("snapshotId") == "" || len(params["snapshotId"]) != 1 {
			respond(w, nil, invalidSnapshot)
			return
		}
		h.serveTicketPage(w, ctx, scope, params, differentOnly)
		return
	}
	limit, cursor, err := pageParameters(params)
	if err == nil && cursor != "" {
		err = invalidCursor
	}
	if err != nil {
		respond(w, nil, err)
		return
	}

	var result TicketPage
	err = pgx.BeginTxFunc(ctx, h.pool, matrixTransaction, func(tx pgx.Tx) error {
		m, err := readMatrix(ctx, tx, scope.workspace, scope.boards)
		if err != nil {
			return err
		}
		rows := m.ticketRows()
		items := make([]TicketRow, 0, min(len(rows), limit))
		contents := newSnapshotContents()
		for _, row := range rows {
			if differentOnly && !row.Different {
				continue
			}
			contents.members = append(contents.members, snapshotMember{Scope: ticketIndex, SortKey: len(contents.members) + 1, Item: row})
			if len(items) < limit {
				items = append(items, row)
			}
		}
		total := len(contents.members)
		contents.addScope(ticketIndex, &total)
		snapshot, err := createSnapshot(ctx, tx, scope, m.columns, differentOnly, contents)
		result = TicketPage{Snapshot: snapshot.Snapshot, TotalTickets: total, Items: items}
		if total > limit {
			result.NextCursor = snapshot.cursor(ticketIndex, len(items), limit)
		}
		return err
	})
	respond(w, result, err)
}

func (h handler) serveTicketPage(w http.ResponseWriter, ctx context.Context, scope snapshotScope, params url.Values, differentOnly bool) {
	var result TicketPage
	err := pgx.BeginTxFunc(ctx, h.pool, pageTransaction, func(tx pgx.Tx) error {
		snapshot, err := loadSnapshot(ctx, tx, scope, params.Get("snapshotId"))
		if err != nil {
			return err
		}
		if differentOnly != snapshot.differentOnly {
			return invalidCursor
		}
		limit, cursor, err := pageParameters(params)
		if err != nil {
			return err
		}
		result.Snapshot = snapshot.Snapshot
		result.TotalTickets, err = readScopeCount(ctx, tx, snapshot, ticketIndex)
		if err != nil {
			return err
		}
		result.Items, result.NextCursor, err = readSnapshotPage[TicketRow](ctx, tx, snapshot, ticketIndex, cursor, limit)
		return err
	})
	respond(w, result, err)
}

func pageParameters(params url.Values) (limit int, cursor string, err error) {
	limit = 25
	if params.Has("limit") {
		limit, err = strconv.Atoi(params.Get("limit"))
		if err != nil || len(params["limit"]) != 1 || limit < 1 || limit > 100 {
			return 0, "", invalidLimit
		}
	}
	cursor = params.Get("cursor")
	if params.Has("cursor") && (cursor == "" || len(params["cursor"]) != 1) {
		return 0, "", invalidCursor
	}
	return limit, cursor, nil
}
