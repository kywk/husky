package controlcenter

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/orchestration"
	"husky/internal/store"
)

type snapshotScope struct {
	workspace, subject, endpoint string
	boards                       []string
}

type savedSnapshot struct {
	Snapshot
	id            string
	signingKey    string
	differentOnly bool
}

type scopeCount struct {
	Scope string `json:"scope"`
	Total *int   `json:"total"`
}

type snapshotMember struct {
	Scope   string `json:"scope"`
	SortKey int    `json:"key"`
	Item    any    `json:"item"`
}

type snapshotContents struct {
	metadata map[string]store.TicketMetadata
	scopes   []scopeCount
	members  []snapshotMember
}

func newSnapshotContents() snapshotContents {
	return snapshotContents{scopes: []scopeCount{}, members: []snapshotMember{}}
}

func (c *snapshotContents) addScope(scope string, total *int) {
	c.scopes = append(c.scopes, scopeCount{Scope: scope, Total: total})
}

func (c *snapshotContents) addTickets(scope string, keys []string) (*int, []TicketRef) {
	total := len(keys)
	c.addScope(scope, &total)
	for i, key := range keys {
		c.members = append(c.members, snapshotMember{Scope: scope, SortKey: i + 1, Item: TicketRef{TicketKey: key, TicketFields: c.metadata[key].TicketFields}})
	}
	return &total, c.ticketPreview(keys)
}

func cellScope(board, column, target string) string {
	data, _ := json.Marshal([3]string{board, column, target})
	return string(data)
}

const ticketIndex = "tickets"

const createSnapshotSQL = `
	WITH snapshot AS (
	    INSERT INTO control_center_read_snapshots (workspace_id, subject_id, endpoint, board_ids, different_only, columns)
	    VALUES ($1, $2, $3, $4, $5, $6::jsonb) RETURNING id, as_of, expires_at
	), scopes AS (
	    INSERT INTO control_center_snapshot_scopes (snapshot_id, scope, total_tickets)
	    SELECT snapshot.id, input.scope, input.total FROM snapshot
	    CROSS JOIN jsonb_to_recordset($7::jsonb) AS input(scope text, total integer)
	    RETURNING snapshot_id, scope
	), members AS (
	    INSERT INTO control_center_snapshot_members (snapshot_id, scope, sort_key, item)
	    SELECT s.snapshot_id, s.scope, input.key, input.item FROM scopes s
	    JOIN jsonb_to_recordset($8::jsonb) AS input(scope text, key bigint, item jsonb) USING (scope)
	)
	SELECT id::text, as_of, expires_at, signing_key FROM snapshot CROSS JOIN control_center_snapshot_signing
`

func createSnapshot(ctx context.Context, db orchestration.Queryer, scope snapshotScope, columns []Column,
	differentOnly bool, contents snapshotContents) (savedSnapshot, error) {
	snapshot := savedSnapshot{Snapshot: Snapshot{WorkspaceID: scope.workspace, Columns: columns}, differentOnly: differentOnly}
	err := db.QueryRow(ctx, createSnapshotSQL, scope.workspace, scope.subject, scope.endpoint, scope.boards,
		differentOnly, columns, contents.scopes, contents.members).
		Scan(&snapshot.id, &snapshot.AsOf, &snapshot.ExpiresAt, &snapshot.signingKey)
	if err != nil {
		return savedSnapshot{}, err
	}
	snapshot.AsOf, snapshot.ExpiresAt = snapshot.AsOf.UTC(), snapshot.ExpiresAt.UTC()
	claims := snapshotClaims{ID: snapshot.id, Expires: snapshot.ExpiresAt.UnixMicro()}
	snapshot.SnapshotID = seal(snapshot.signingKey, scope.signatureContext(), claims)
	return snapshot, nil
}

type snapshotClaims struct {
	ID      string `json:"id"`
	Expires int64  `json:"expires"`
}

func (s snapshotScope) signatureContext() []string {
	return []string{"snapshot", s.endpoint, s.workspace, s.subject}
}

func loadSnapshot(ctx context.Context, db orchestration.Queryer, scope snapshotScope, token string) (savedSnapshot, error) {
	var claims snapshotClaims
	var id pgtype.UUID
	body, signature, ok := unseal(token, &claims)
	if !ok || id.Scan(claims.ID) != nil || !id.Valid || claims.Expires <= 0 {
		return savedSnapshot{}, invalidSnapshot
	}
	result := savedSnapshot{Snapshot: Snapshot{WorkspaceID: scope.workspace, SnapshotID: token}, id: claims.ID}
	var now time.Time
	var asOf, expires *time.Time
	var boards []string
	err := db.QueryRow(ctx, `
		SELECT signing_key, clock_timestamp(), s.as_of, s.expires_at, COALESCE(s.board_ids, '{}'),
		       COALESCE(s.columns, '[]'::jsonb), COALESCE(s.different_only, false)
		  FROM control_center_snapshot_signing k
		  LEFT JOIN control_center_read_snapshots s ON
		       (s.id, s.workspace_id, s.subject_id, s.endpoint) = ($1, $2, $3, $4)
	`, id, scope.workspace, scope.subject, scope.endpoint).Scan(&result.signingKey, &now, &asOf, &expires,
		&boards, &result.Columns, &result.differentOnly)
	if err != nil {
		return savedSnapshot{}, err
	}
	if !hmac.Equal(signature, sign(result.signingKey, scope.signatureContext(), body)) {
		return savedSnapshot{}, store.ErrNotFound
	}
	if claims.Expires <= now.UnixMicro() || (expires != nil && !expires.After(now)) {
		return savedSnapshot{}, snapshotExpired
	}
	if asOf == nil || expires == nil {
		return savedSnapshot{}, store.ErrNotFound
	}
	if !slices.Equal(boards, scope.boards) {
		return savedSnapshot{}, snapshotScopeChanged
	}
	result.AsOf, result.ExpiresAt = asOf.UTC(), expires.UTC()
	return result, nil
}

func readScopeCount(ctx context.Context, db orchestration.Queryer, snapshot savedSnapshot, scope string) (int, error) {
	var count *int
	err := db.QueryRow(ctx, `
		SELECT total_tickets FROM control_center_snapshot_scopes WHERE snapshot_id = $1 AND scope = $2
	`, snapshot.id, scope).Scan(&count)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return 0, store.ErrNotFound
	case err != nil:
		return 0, err
	case count == nil:
		return 0, evidenceUnavailable
	default:
		return *count, nil
	}
}

type cursorClaims struct {
	Last  int `json:"last"`
	Limit int `json:"limit"`
}

func (s savedSnapshot) cursor(scope string, last, limit int) string {
	return seal(s.signingKey, []string{"cursor", s.id, scope}, cursorClaims{Last: last, Limit: limit})
}

func (s savedSnapshot) cursorAfter(scope, cursor string, limit int) (int, error) {
	var claims cursorClaims
	body, signature, ok := unseal(cursor, &claims)
	if !ok || claims.Last <= 0 || claims.Limit != limit ||
		!hmac.Equal(signature, sign(s.signingKey, []string{"cursor", s.id, scope}, body)) {
		return 0, invalidCursor
	}
	return claims.Last, nil
}

const snapshotPageSQL = `
	SELECT sort_key, item FROM control_center_snapshot_members
	 WHERE snapshot_id = $1 AND scope = $2 AND sort_key > $3
	 ORDER BY sort_key LIMIT $4
`

func readSnapshotPage[T any](ctx context.Context, db orchestration.Queryer, snapshot savedSnapshot,
	scope, cursor string, limit int) ([]T, string, error) {
	var after int
	if cursor != "" {
		var err error
		after, err = snapshot.cursorAfter(scope, cursor, limit)
		if err != nil {
			return nil, "", err
		}
	}
	rows, err := db.Query(ctx, snapshotPageSQL, snapshot.id, scope, after, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	items := make([]T, 0, limit)
	var key int
	for rows.Next() {
		if len(items) == limit {
			return items, snapshot.cursor(scope, key, limit), nil
		}
		var item T
		if err := rows.Scan(&key, &item); err != nil {
			return nil, "", err
		}
		items = append(items, item)
	}
	return items, "", rows.Err()
}

func seal(key string, scope []string, claims any) string {
	body, _ := json.Marshal(claims)
	return base64.RawURLEncoding.EncodeToString(append(body, sign(key, scope, body)...))
}

func unseal(token string, claims any) (body, signature []byte, ok bool) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) <= sha256.Size {
		return nil, nil, false
	}
	body, signature = raw[:len(raw)-sha256.Size], raw[len(raw)-sha256.Size:]
	return body, signature, json.Unmarshal(body, claims) == nil
}

func sign(key string, scope []string, body []byte) []byte {
	mac := hmac.New(sha256.New, []byte(key))
	encodedScope, _ := json.Marshal(scope)
	_, _ = mac.Write(encodedScope)
	_, _ = mac.Write(body)
	return mac.Sum(nil)
}
