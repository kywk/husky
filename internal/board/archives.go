package board

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/orchestration"
	"husky/internal/server"
	"husky/internal/store"
)

const (
	archivePageSize     = 25
	archiveMaxPageSize  = 100
	archiveCursorPrefix = "archives:"
)

type archiveSummary struct {
	ID          string    `json:"id"`
	ReleaseKey  string    `json:"releaseKey"`
	RunID       string    `json:"runId"`
	PublishedAt time.Time `json:"publishedAt"`
}

type archivePage struct {
	Items      []archiveSummary `json:"items"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

type archiveCursor struct {
	publishedAt time.Time
	id          pgtype.UUID
}

func (h handler) listArchivePage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeCode(w, http.StatusBadRequest, "invalid_request")
		return
	}
	limit := archivePageSize
	if values, ok := params["limit"]; ok {
		limit, err = strconv.Atoi(values[0])
		if len(values) != 1 || err != nil || limit < 1 || limit > archiveMaxPageSize {
			writeCode(w, http.StatusBadRequest, "invalid_limit")
			return
		}
	}
	var after *archiveCursor
	if values, ok := params["cursor"]; ok {
		after = decodeArchiveCursor(board.ID, values[0])
		if len(values) != 1 || after == nil {
			writeCode(w, http.StatusBadRequest, "invalid_cursor")
			return
		}
	}
	page, err := readArchivePage(ctx, h.db.Pool(), board.ID, limit, after)
	respond(w, http.StatusOK, page, err)
}

func decodeArchiveCursor(boardID, value string) *archiveCursor {
	// The archive scope, timestamp, and UUID fit within this encoded length.
	if len(value) > 160 {
		return nil
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	parts := strings.Split(string(decoded), "|")
	if err != nil || len(parts) != 3 || parts[0] != archiveCursorPrefix+boardID {
		return nil
	}
	at, err := time.Parse(time.RFC3339Nano, parts[1])
	var id pgtype.UUID
	if err != nil || id.Scan(parts[2]) != nil || id.String() != parts[2] {
		return nil
	}
	return &archiveCursor{publishedAt: at, id: id}
}

func readArchivePage(ctx context.Context, db orchestration.Queryer, boardID string, limit int, after *archiveCursor) (archivePage, error) {
	query := `
		SELECT id, snapshot->>'releaseKey', snapshot->>'runId', published_at
		FROM release_archives WHERE board_id = $1`
	args := []any{boardID, limit + 1}
	if after != nil {
		// The timestamp bound lets the archive index seek to the cursor's time.
		query += ` AND published_at <= $3 AND (published_at < $3 OR id > $4)`
		args = append(args, after.publishedAt, after.id)
	}
	rows, err := db.Query(ctx, query+` ORDER BY published_at DESC, id ASC LIMIT $2`, args...)
	if err != nil {
		return archivePage{}, err
	}
	items, err := pgx.AppendRows(make([]archiveSummary, 0, limit+1), rows, func(row pgx.CollectableRow) (archiveSummary, error) {
		var item archiveSummary
		err := row.Scan(&item.ID, &item.ReleaseKey, &item.RunID, &item.PublishedAt)
		item.PublishedAt = item.PublishedAt.UTC()
		return item, err
	})
	if err != nil {
		return archivePage{}, err
	}
	page := archivePage{Items: items}
	if len(items) > limit {
		last := items[limit-1]
		value := archiveCursorPrefix + boardID + "|" + last.PublishedAt.Format(time.RFC3339Nano) + "|" + last.ID
		page.Items = items[:limit]
		page.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(value))
	}
	return page, nil
}

func (h handler) getArchive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	value := r.PathValue("archiveId")
	var id pgtype.UUID
	if err := id.Scan(value); err != nil || !strings.EqualFold(id.String(), value) {
		server.WriteError(w, store.ErrNotFound)
		return
	}
	var snapshot json.RawMessage
	err = h.db.Pool().QueryRow(ctx, `SELECT snapshot FROM release_archives WHERE board_id = $1 AND id = $2`, board.ID, id).Scan(&snapshot)
	respond(w, http.StatusOK, snapshot, err)
}
