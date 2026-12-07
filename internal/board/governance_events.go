package board

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/governance"
	"husky/internal/server"
)

const (
	governancePageSize     = 25
	governanceMaxPageSize  = 100
	governanceCursorPrefix = "governance-v1:"
)

type governancePage struct {
	Items      []governance.Entry `json:"items"`
	NextCursor string             `json:"nextCursor,omitempty"`
}

func (h handler) listGovernanceEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		respond(w, http.StatusOK, nil, err)
		return
	}
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeCode(w, http.StatusBadRequest, "invalid_cursor")
		return
	}
	query := governance.Query{WorkspaceID: board.WorkspaceID, BoardID: board.ID, Limit: governancePageSize}
	if values, ok := params["limit"]; ok {
		query.Limit, err = strconv.Atoi(values[0])
		if len(values) != 1 || err != nil || query.Limit < 1 || query.Limit > governanceMaxPageSize {
			writeCode(w, http.StatusBadRequest, "invalid_limit")
			return
		}
	}
	if values, ok := params["cursor"]; ok {
		query.After = decodeGovernanceCursor(board.ID, values[0])
		if len(values) != 1 || query.After == nil {
			writeCode(w, http.StatusBadRequest, "invalid_cursor")
			return
		}
	}
	_, err = h.server.RequireBoardAdmin(ctx, board.ID)
	if err != nil && !errors.Is(err, server.ErrForbidden) {
		respond(w, http.StatusOK, nil, err)
		return
	}
	query.IncludeConnections = err == nil

	limit := query.Limit
	query.Limit++
	items, err := governance.List(ctx, h.db.Pool(), query)
	page := governancePage{Items: items}
	if err == nil && len(items) > limit {
		page.Items = items[:limit]
		last := items[limit-1]
		value := governanceCursorPrefix + board.ID + "|" + last.At.Format(time.RFC3339Nano) + "|" + last.ID
		page.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(value))
	}
	respond(w, http.StatusOK, page, err)
}

func decodeGovernanceCursor(boardID, value string) *governance.Position {
	if len(value) > 180 {
		return nil
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	parts := strings.Split(string(decoded), "|")
	if err != nil || len(parts) != 3 || parts[0] != governanceCursorPrefix+boardID {
		return nil
	}
	at, err := time.Parse(time.RFC3339Nano, parts[1])
	var id pgtype.UUID
	if err != nil || id.Scan(parts[2]) != nil || id.String() != parts[2] {
		return nil
	}
	return &governance.Position{At: at, ID: parts[2]}
}
