package board

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/domain"
	"husky/internal/server"
	"husky/internal/store"
)

type cardComment struct {
	ID        string           `json:"id"`
	BoardID   string           `json:"boardId"`
	CardID    string           `json:"cardId"`
	Author    domain.NamedUser `json:"author"`
	Body      string           `json:"body"`
	UpdatedAt *time.Time       `json:"updatedAt,omitempty"`
	CreatedAt time.Time        `json:"createdAt"`
}

type cardCommentPage struct {
	BoardID    string        `json:"boardId"`
	CardID     string        `json:"cardId"`
	Items      []cardComment `json:"items"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

type cardCommentInput struct {
	Body            string `json:"body"`
	ClientRequestID string `json:"clientRequestId"`
}

func (h *cardCollaboration) getCardComments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope, err := h.withCard(ctx, r)
	if err != nil {
		respondCard(w, 0, nil, err)
		return
	}
	page, err := h.getCardPage(r, scope, "comments")
	if err != nil {
		respondCard(w, 0, nil, err)
		return
	}
	result, err := h.readCardComments(ctx, scope, page)
	respondCard(w, http.StatusOK, result, err)
}

func (h *cardCollaboration) readCardComments(ctx context.Context, scope cardScope, page cardPage) (cardCommentPage, error) {
	var afterAt *time.Time
	var afterID pgtype.UUID
	if page.after.ID != "" {
		afterAt = &page.after.At
		afterID, _ = parseCardUUID(page.after.ID)
	}
	rows, err := h.db.Pool().Query(ctx, `SELECT `+commentFields+` FROM card_comments
		WHERE (board_id, card_id) = ($1, $2) AND deleted_at IS NULL AND ($3::timestamptz IS NULL OR (created_at, id) > ($3, $4))
		ORDER BY created_at, id LIMIT $5`, scope.Board.ID, scope.CardID, afterAt, afterID, page.limit+1)
	if err != nil {
		return cardCommentPage{}, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (cardComment, error) { return scanCardComment(row) })
	if err != nil {
		return cardCommentPage{}, err
	}
	result := cardCommentPage{BoardID: scope.Board.ID, CardID: scope.CardID, Items: items}
	if len(items) > page.limit {
		last := items[page.limit-1]
		result.NextCursor = page.cursor(cardCursor{At: last.CreatedAt, ID: last.ID})
		result.Items = items[:page.limit]
	}
	return result, nil
}

func (h *cardCollaboration) postCardComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope, err := h.withCard(ctx, r)
	if err != nil {
		respondCard(w, 0, nil, err)
		return
	}
	authorID, valid := parseCardUUID(scope.Actor.ID)
	if !valid || !scope.Actor.NamedUser || scope.Actor.DevelopmentAdmin {
		server.WriteError(w, server.ErrForbidden)
		return
	}
	var input cardCommentInput
	if !decodeComment(w, r, &input) {
		return
	}
	requestID, valid := parseCardUUID(input.ClientRequestID)
	body := strings.TrimSpace(input.Body)
	if !valid || !validCardText(body, 4000) {
		writeCode(w, http.StatusBadRequest, "invalid_request")
		return
	}
	comment, created, err := h.writeCardComment(ctx, scope, authorID, requestID, body)
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	respondCard(w, status, comment, err)
}

const commentFields = "id::text, board_id::text, card_id::text, author_id::text, author_display_name, body, created_at, updated_at"

func scanCardComment(row pgx.Row) (cardComment, error) {
	var result cardComment
	err := row.Scan(&result.ID, &result.BoardID, &result.CardID, &result.Author.ID, &result.Author.DisplayName, &result.Body, &result.CreatedAt, &result.UpdatedAt)
	result.CreatedAt = result.CreatedAt.UTC()
	return result, err
}

func (h *cardCollaboration) writeCardComment(ctx context.Context, scope cardScope, authorID, requestID pgtype.UUID, body string) (cardComment, bool, error) {
	var comment cardComment
	var created bool
	err := pgx.BeginTxFunc(ctx, h.db.Pool(), pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `SELECT display_name FROM users WHERE id = $1 AND disabled_at IS NULL FOR SHARE`, authorID).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return server.ErrForbidden
		}
		if err != nil {
			return err
		}
		comment, err = scanCardComment(tx.QueryRow(ctx, `INSERT INTO card_comments
			(board_id, card_id, author_id, client_request_id, author_display_name, body)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (board_id, card_id, author_id, client_request_id) DO NOTHING
			RETURNING `+commentFields, scope.Board.ID, scope.CardID, authorID, requestID, name, body))
		if !errors.Is(err, pgx.ErrNoRows) {
			created = err == nil
			return err
		}
		// A separate read-committed statement sees the row even if the other writer committed during INSERT.
		comment, err = scanCardComment(tx.QueryRow(ctx, `SELECT `+commentFields+` FROM card_comments
			WHERE (board_id, card_id, author_id, client_request_id) = ($1, $2, $3, $4) AND deleted_at IS NULL`, scope.Board.ID, scope.CardID, authorID, requestID))
		if err == nil && comment.Body != body {
			return cardRouteError{http.StatusConflict, "comment_request_conflict"}
		}
		return err
	})
	return comment, created, err
}

func validCardText(value string, limit int) bool {
	return value != "" && !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= limit
}

func decodeComment(w http.ResponseWriter, r *http.Request, input any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeCode(w, http.StatusBadRequest, "invalid_request")
		return false
	}
	return true
}

func (h *cardCollaboration) changeComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope, err := h.withCard(ctx, r)
	if err != nil {
		respondCard(w, 0, nil, err)
		return
	}
	author, ok := parseCardUUID(scope.Actor.ID)
	if !ok || !scope.Actor.NamedUser || scope.Actor.DevelopmentAdmin {
		server.WriteError(w, server.ErrForbidden)
		return
	}
	id, ok := parseCardUUID(r.PathValue("comment"))
	if !ok {
		server.WriteError(w, store.ErrNotFound)
		return
	}
	var input struct {
		Body string `json:"body"`
	}
	if r.Method == http.MethodPatch {
		if !decodeComment(w, r, &input) {
			return
		}
		input.Body = strings.TrimSpace(input.Body)
		if !validCardText(input.Body, 4000) {
			writeCode(w, 400, "invalid_request")
			return
		}
	}
	var result cardComment
	err = pgx.BeginFunc(ctx, h.db.Pool(), func(tx pgx.Tx) error {
		var owned bool
		err := tx.QueryRow(ctx, `SELECT c.author_id=$4 AND u.disabled_at IS NULL
				FROM card_comments c JOIN users u ON u.id=c.author_id
				WHERE (c.board_id,c.card_id,c.id)=($1,$2,$3) AND c.deleted_at IS NULL
				FOR UPDATE OF c FOR SHARE OF u`, scope.Board.ID, scope.CardID, id, author).Scan(&owned)
		if err != nil {
			return err
		}
		if !owned {
			return server.ErrForbidden
		}
		if r.Method == http.MethodDelete {
			_, err = tx.Exec(ctx, `UPDATE card_comments SET deleted_at=clock_timestamp(),deleted_by=$2 WHERE id=$1`, id, author)
		} else {
			result, err = scanCardComment(tx.QueryRow(ctx, `UPDATE card_comments SET body=$2,updated_at=clock_timestamp() WHERE id=$1 RETURNING `+commentFields, id, input.Body))
		}
		return err
	})
	if err == nil && r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	respondCard(w, http.StatusOK, result, err)
}
