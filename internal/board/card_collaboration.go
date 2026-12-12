package board

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

type cardCollaboration struct {
	handler
	cursorKey [32]byte
	platforms map[string]provider.IncomingMergeRequests
	snapshots mrSnapshots
}

// RegisterCardCollaboration adds the detail and collaboration reads beside the existing card move route.
func RegisterCardCollaboration(srv *server.Server, db *store.Store, platforms map[string]provider.IncomingMergeRequests) error {
	h := &cardCollaboration{handler: handler{server: srv, db: db}, platforms: platforms, snapshots: newMRSnapshots()}
	if _, err := rand.Read(h.cursorKey[:]); err != nil {
		return err
	}
	const card = "/api/v1/boards/{id}/cards/{card}"
	srv.Handle("GET "+card, h.getCardDetail)
	srv.Handle("GET "+card+"/comments", h.getCardComments)
	srv.Handle("POST "+card+"/comments", h.postCardComment)
	srv.Handle("PATCH "+card+"/comments/{comment}", h.changeComment)
	srv.Handle("DELETE "+card+"/comments/{comment}", h.changeComment)
	srv.Handle("GET "+card+"/incoming-merge-requests", h.getCardMergeRequests)
	return nil
}

type cardScope struct {
	Board   store.Board
	CardID  string
	Actor   domain.Subject
	Ref     string
	Ticket  string
	Archive bool
}

func (h *cardCollaboration) authorizeCard(r *http.Request, db orchestration.Queryer, board store.Board) (cardScope, error) {
	ctx := r.Context()
	actor, _ := server.SubjectFromContext(ctx)
	cardID, ok := parseCardUUID(r.PathValue("card"))
	if !ok {
		return cardScope{}, store.ErrNotFound
	}
	scope := cardScope{Board: board, CardID: cardID.String(), Actor: actor}
	err := db.QueryRow(ctx, `
		SELECT c.branch_ref, c.ticket_key, (c.archived_at IS NOT NULL OR l.archived_at IS NOT NULL)
		FROM cards c JOIN board_lists l ON (l.board_id, l.id) = (c.board_id, c.list_id)
		WHERE (c.board_id, c.id) = ($1, $2)
	`, board.ID, cardID).Scan(&scope.Ref, &scope.Ticket, &scope.Archive)
	return scope, err
}

func parseCardUUID(value string) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if len(value) != 36 || id.Scan(value) != nil || !strings.EqualFold(value, id.String()) {
		return pgtype.UUID{}, false
	}
	return id, true
}

type cardRouteError struct {
	status int
	code   string
}

func (e cardRouteError) Error() string { return e.code }

func respondCard(w http.ResponseWriter, status int, data any, err error) {
	var routeError cardRouteError
	if errors.As(err, &routeError) {
		writeCode(w, routeError.status, routeError.code)
		return
	}
	respond(w, status, data, err)
}

type cardCursor struct {
	At       time.Time `json:"at"`
	ID       string    `json:"id"`
	Ordinal  int       `json:"ordinal,omitempty"`
	Snapshot string    `json:"snapshot,omitempty"`
}

type cardPage struct {
	key   [32]byte
	scope string
	limit int
	after cardCursor
}

func (h *cardCollaboration) getCardPage(r *http.Request, scope cardScope, endpoint string) (cardPage, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	invalid := cardRouteError{http.StatusBadRequest, "invalid_cursor"}
	if err != nil {
		return cardPage{}, invalid
	}
	limit := 25
	if query.Has("limit") {
		var err error
		limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > 100 || len(query["limit"]) != 1 {
			return cardPage{}, cardRouteError{http.StatusBadRequest, "invalid_limit"}
		}
	}
	page := cardPage{key: h.cursorKey, limit: limit, scope: strings.Join([]string{
		endpoint, scope.Actor.ID, scope.Board.WorkspaceID, scope.Board.ID, scope.CardID, strconv.Itoa(limit),
	}, "\x00")}
	if !query.Has("cursor") {
		return page, nil
	}
	value := query.Get("cursor")
	if len(value) > 512 || len(query["cursor"]) != 1 {
		return cardPage{}, invalid
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || len(raw) <= sha256.Size {
		return cardPage{}, invalid
	}
	body := raw[sha256.Size:]
	if !hmac.Equal(raw[:sha256.Size], page.signature(body)) || json.Unmarshal(body, &page.after) != nil {
		return cardPage{}, invalid
	}
	return page, nil
}

func (p cardPage) signature(body []byte) []byte {
	signer := hmac.New(sha256.New, p.key[:])
	_, _ = signer.Write([]byte(p.scope + "\x00"))
	_, _ = signer.Write(body)
	return signer.Sum(nil)
}

func (p cardPage) cursor(after cardCursor) string {
	body, _ := json.Marshal(after)
	return base64.RawURLEncoding.EncodeToString(append(p.signature(body), body...))
}

func (h *cardCollaboration) withCard(ctx context.Context, r *http.Request) (cardScope, error) {
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		return cardScope{}, err
	}
	return h.authorizeCard(r, h.db.Pool(), board)
}
