package board

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"husky/internal/governance"
	"husky/internal/server"
	"husky/internal/store"
)

type workspaceSettings struct {
	WorkspaceID       string `json:"workspaceId"`
	TicketURLTemplate string `json:"ticketUrlTemplate"`
}

// Existing cursors receive snapshot_expired and the next first page rebuilds the projection.
func expireTicketSnapshots(ctx context.Context, tx pgx.Tx, workspace string) error {
	_, err := tx.Exec(ctx, `UPDATE control_center_read_snapshots SET expires_at=statement_timestamp()
		WHERE workspace_id=$1 AND expires_at>statement_timestamp()`, workspace)
	return err
}

func (h handler) workspaceSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authorize := h.server.Workspace
	if r.Method == http.MethodPut {
		authorize = h.server.RequireWorkspaceAdmin
	}
	ws, err := authorize(ctx, r.PathValue("workspace"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	result := workspaceSettings{WorkspaceID: ws.ID}
	if r.Method == http.MethodGet {
		err = h.db.Pool().QueryRow(ctx, `SELECT ticket_url_template FROM workspaces WHERE id=$1`, ws.ID).Scan(&result.TicketURLTemplate)
		respond(w, http.StatusOK, result, err)
		return
	}
	var input struct {
		Template *string `json:"ticketUrlTemplate"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	if input.Template == nil || !store.ValidTicketURLTemplate(*input.Template) {
		writeCode(w, http.StatusBadRequest, "invalid_ticket_url_template")
		return
	}
	result.TicketURLTemplate = *input.Template
	actor, _ := server.SubjectFromContext(ctx)
	err = pgx.BeginFunc(ctx, h.db.Pool(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE workspaces SET ticket_url_template=$2 WHERE id=$1`, ws.ID, result.TicketURLTemplate); err != nil {
			return err
		}
		if err := governance.Record(ctx, tx, governance.Event{
			WorkspaceID: ws.ID, ActorID: actor.ID,
			Action: governance.WorkspaceSettingsUpdated, SubjectID: ws.ID,
		}); err != nil {
			return err
		}
		return expireTicketSnapshots(ctx, tx, ws.ID)
	})
	respond(w, http.StatusOK, result, err)
}

func (h handler) ticketMetadata(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	boards, err := h.server.VisibleBoards(ctx, r.PathValue("workspace"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	if len(boards) == 0 {
		server.WriteError(w, store.ErrNotFound)
		return
	}
	workspace, key := boards[0].WorkspaceID, r.PathValue("key")
	ids := make([]string, len(boards))
	for i, b := range boards {
		ids[i] = b.ID
	}
	var input struct {
		Title *string `json:"title"`
		Notes *string `json:"notes"`
	}
	if r.Method == http.MethodPut {
		if !decodeBody(w, r, &input) {
			return
		}
		if input.Title == nil || input.Notes == nil || utf8.RuneCountInString(*input.Title) > 200 || utf8.RuneCountInString(*input.Notes) > 4000 ||
			strings.ContainsRune(*input.Title, 0) || strings.ContainsRune(*input.Notes, 0) {
			writeCode(w, http.StatusBadRequest, "invalid_ticket_metadata")
			return
		}
	}
	actor, _ := server.SubjectFromContext(ctx)
	var result store.TicketMetadata
	err = pgx.BeginFunc(ctx, h.db.Pool(), func(tx pgx.Tx) error {
		// A guessed key must not expose tickets restricted to other repositories.
		var visible bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM cards WHERE board_id=ANY($1::text[]::uuid[]) AND ticket_key=$2
			UNION ALL
			SELECT 1 FROM release_archive_ticket_cards WHERE board_id=ANY($1::text[]::uuid[]) AND ticket_key=$2
		)`, ids, key).Scan(&visible); err != nil {
			return err
		}
		if !visible {
			return store.ErrNotFound
		}
		if r.Method == http.MethodPut {
			if _, err := tx.Exec(ctx, `INSERT INTO workspace_ticket_metadata(workspace_id,ticket_key,title,notes,updated_by)
				VALUES ($1,$2,$3,$4,$5) ON CONFLICT(workspace_id,ticket_key) DO UPDATE
				SET title=excluded.title, notes=excluded.notes, updated_by=excluded.updated_by, updated_at=clock_timestamp()`,
				workspace, key, *input.Title, *input.Notes, actor.ID); err != nil {
				return err
			}
			if err := expireTicketSnapshots(ctx, tx, workspace); err != nil {
				return err
			}
		}
		items, err := store.ReadTicketMetadata(ctx, tx, workspace, []string{key})
		result = items[key]
		return err
	})
	respond(w, http.StatusOK, result, err)
}
