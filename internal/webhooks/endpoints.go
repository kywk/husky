package webhooks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"husky/internal/store"
)

type scope struct {
	boardID     string
	targetID    string
	workspaceID string
}

type endpoint struct {
	ID                string     `json:"id"`
	Name              string     `json:"name"`
	Format            string     `json:"format"`
	URL               string     `json:"url,omitempty"`
	Events            []string   `json:"events"`
	Enabled           bool       `json:"enabled"`
	Revision          int64      `json:"revision"`
	SigningConfigured bool       `json:"signingConfigured"`
	DeletedAt         *time.Time `json:"deletedAt,omitempty"`
}

type endpointVersion struct {
	endpoint
	keyRef          string
	urlRef          string
	routingRevision int64
}

type endpointInput struct {
	Name          string   `json:"name"`
	Format        string   `json:"format"`
	URL           string   `json:"url"`
	URLRef        *string  `json:"urlRef"`
	Events        []string `json:"events"`
	Enabled       *bool    `json:"enabled"`
	SigningKeyRef *string  `json:"signingKeyRef"`
}

type revisionConflict struct{ current int64 }

func (e revisionConflict) Error() string { return "webhook revision conflict" }

func invalid(message string) error { return fmt.Errorf("%w: %s", store.ErrInvalid, message) }

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}

func validID(id string) bool {
	var uuid pgtype.UUID
	return len(id) == 36 && uuid.Scan(id) == nil && uuid.Valid
}

func (p outboundPolicy) validate(ctx context.Context, in endpointInput, current endpointVersion) (endpointVersion, error) {
	next := current
	next.Name, next.URL, next.Events = strings.TrimSpace(in.Name), strings.TrimSpace(in.URL), in.Events
	if next.Name == "" || utf8.RuneCountInString(next.Name) > 100 || strings.ContainsFunc(next.Name, unicode.IsControl) {
		return next, invalid("請填寫 1 至 100 字的端點名稱。")
	}
	if in.Enabled == nil {
		return next, invalid("請指定端點是否啟用。")
	}
	next.Enabled = *in.Enabled
	if err := validEvents(in.Events); err != nil {
		return next, err
	}
	switch in.Format {
	case formatHusky, formatSlack, formatTeams:
		next.Format = in.Format
	case "":
		if next.Format == "" {
			next.Format = formatHusky
		}
	default:
		return next, invalid("通知格式必須為 husky、slack 或 teams。")
	}
	if next.Format != formatHusky {
		return p.validateChat(ctx, in, current, next)
	}
	if in.URLRef != nil && strings.TrimSpace(*in.URLRef) != "" {
		return next, invalid("Husky 格式請直接填寫 Webhook 網址。")
	}
	next.urlRef = ""
	if in.SigningKeyRef != nil {
		next.keyRef = strings.TrimSpace(*in.SigningKeyRef)
	}
	if next.Enabled && next.keyRef == "" {
		return next, invalid("啟用端點前請設定簽章金鑰參照。")
	}
	if next.keyRef != "" && (next.keyRef != current.keyRef || (next.Enabled && !current.Enabled)) &&
		!p.keyConfigured(next.keyRef) {
		return next, invalid("找不到可用的簽章金鑰參照。")
	}
	// An operator can disable an existing destination after the platform revokes it.
	if next.Enabled || next.URL != current.URL {
		if err := p.checkDestination(ctx, next.URL); errors.Is(err, errDestination) {
			return next, invalid("請使用出站允許清單中的 HTTPS 網址。")
		} else if err != nil {
			return next, invalid("無法驗證此 Webhook 網址的 DNS 與目的位址。")
		}
	}
	next.SigningConfigured = next.keyRef != ""
	return next, nil
}

func validEvents(events []string) error {
	seen := make(map[string]bool, len(events))
	for _, event := range events {
		switch event {
		case "merge_failed", "deploy_failed", "deploy_succeeded":
		default:
			return invalid("含有無法辨識的 Webhook 事件。")
		}
		if seen[event] {
			return invalid("Webhook 事件不可重複。")
		}
		seen[event] = true
	}
	if len(seen) == 0 {
		return invalid("請至少選擇一個通知事件。")
	}
	return nil
}

// 聊天網址是機密：錯誤訊息不得帶出參照檔案的內容。
func (p outboundPolicy) validateChat(ctx context.Context, in endpointInput, current, next endpointVersion) (endpointVersion, error) {
	if next.URL != "" {
		return next, invalid("聊天通知請改用網址參照，勿直接填寫網址。")
	}
	if in.SigningKeyRef != nil && strings.TrimSpace(*in.SigningKeyRef) != "" {
		return next, invalid("聊天通知不使用簽章金鑰。")
	}
	next.keyRef, next.SigningConfigured = "", false
	if in.URLRef != nil && strings.TrimSpace(*in.URLRef) != "" {
		next.urlRef = strings.TrimSpace(*in.URLRef)
	}
	if next.urlRef == "" {
		return next, invalid("請設定聊天網址參照。")
	}
	if next.Enabled || next.urlRef != current.urlRef {
		address, err := p.webhookURL(next.urlRef)
		if err == nil {
			err = p.checkDestination(ctx, address)
		}
		if err != nil {
			return next, invalid("網址參照無法使用。請確認參照名稱，以及網址主機已列入出站允許清單。")
		}
	}
	return next, nil
}

func (p outboundPolicy) checkDestination(ctx context.Context, raw string) error {
	_, host, _, err := p.destination(raw)
	if err != nil {
		return err
	}
	check, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err = p.resolve(check, host)
	return err
}

type registry struct {
	pool *pgxpool.Pool
}

type queryRow interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func targetEnvironment(ctx context.Context, db queryRow, target scope) (string, error) {
	var env string
	err := db.QueryRow(ctx, `SELECT target_environment FROM deployment_webhook_targets
		WHERE board_id = $1 AND target_id = $2`, target.boardID, target.targetID).Scan(&env)
	return env, notFound(err)
}

func (s registry) change(ctx context.Context, target scope, change func(pgx.Tx, string) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var exists int
		if err := tx.QueryRow(ctx, `SELECT 1 FROM boards WHERE id = $1 FOR UPDATE`, target.boardID).Scan(&exists); err != nil {
			return notFound(err)
		}
		env, err := targetEnvironment(ctx, tx, target)
		if err != nil {
			return err
		}
		return change(tx, env)
	})
}

const endpointProjection = `
	SELECT e.id, v.name, v.url, v.events, v.enabled, e.revision, e.deleted_at, v.signing_key_ref, v.routing_revision, v.format, v.url_ref
	FROM deployment_webhook_endpoints e
	JOIN deployment_webhook_endpoint_versions v ON (v.endpoint_id, v.revision) = (e.id, e.revision)
	WHERE e.board_id = $1 AND e.target_id = $2 AND ($3 OR e.deleted_at IS NULL)
`

func scanEndpoint(row pgx.Row) (endpointVersion, error) {
	var v endpointVersion
	err := row.Scan(&v.ID, &v.Name, &v.URL, &v.Events, &v.Enabled, &v.Revision, &v.DeletedAt, &v.keyRef, &v.routingRevision, &v.Format, &v.urlRef)
	v.Enabled = v.Enabled && v.DeletedAt == nil
	v.SigningConfigured = v.keyRef != ""
	if v.DeletedAt != nil {
		at := v.DeletedAt.UTC()
		v.DeletedAt = &at
	}
	return v, notFound(err)
}

func getEndpoint(ctx context.Context, db queryRow, target scope, id string, includeDeleted bool) (endpointVersion, error) {
	if !validID(id) {
		return endpointVersion{}, store.ErrNotFound
	}
	return scanEndpoint(db.QueryRow(ctx, endpointProjection+` AND e.id = $4`, target.boardID, target.targetID, includeDeleted, id))
}

func (s registry) list(ctx context.Context, target scope, includeDeleted bool) ([]endpoint, error) {
	rows, err := s.pool.Query(ctx, endpointProjection+` ORDER BY e.id`, target.boardID, target.targetID, includeDeleted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []endpoint{}
	for rows.Next() {
		item, err := scanEndpoint(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item.endpoint)
	}
	return items, rows.Err()
}

func saveVersion(ctx context.Context, tx pgx.Tx, v endpointVersion) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO deployment_webhook_endpoint_versions (endpoint_id, revision, routing_revision, name, url, events, enabled, signing_key_ref, format, url_ref)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, v.ID, v.Revision, v.routingRevision, v.Name, v.URL, v.Events, v.Enabled, v.keyRef, v.Format, v.urlRef)
	return err
}

func (s registry) create(ctx context.Context, target scope, v endpointVersion) (endpoint, error) {
	v.Revision, v.routingRevision = 1, 1
	err := s.change(ctx, target, func(tx pgx.Tx, _ string) error {
		if err := tx.QueryRow(ctx, `INSERT INTO deployment_webhook_endpoints (board_id, target_id)
			VALUES ($1, $2) RETURNING id`, target.boardID, target.targetID).Scan(&v.ID); err != nil {
			return err
		}
		return saveVersion(ctx, tx, v)
	})
	return v.endpoint, err
}

func (s registry) update(ctx context.Context, target scope, next endpointVersion) (endpoint, error) {
	err := s.change(ctx, target, func(tx pgx.Tx, _ string) error {
		current, err := getEndpoint(ctx, tx, target, next.ID, false)
		if err != nil {
			return err
		}
		if current.Revision != next.Revision {
			return revisionConflict{current.Revision}
		}
		next.Revision++
		routeChanged := next.Format != current.Format || next.URL != current.URL || next.urlRef != current.urlRef || next.keyRef != current.keyRef || next.Enabled != current.Enabled
		if routeChanged {
			next.routingRevision = next.Revision
		}
		if err := saveVersion(ctx, tx, next); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE deployment_webhook_endpoints SET revision = $2 WHERE id = $1`, next.ID, next.Revision); err != nil {
			return err
		}
		if routeChanged {
			return cancelQueued(ctx, tx, next.ID)
		}
		return nil
	})
	return next.endpoint, err
}

func (s registry) remove(ctx context.Context, target scope, id string, expected int64) error {
	return s.change(ctx, target, func(tx pgx.Tx, _ string) error {
		current, err := getEndpoint(ctx, tx, target, id, false)
		if err != nil {
			return err
		}
		if current.Revision != expected {
			return revisionConflict{current.Revision}
		}
		if _, err := tx.Exec(ctx, `UPDATE deployment_webhook_endpoints SET deleted_at = clock_timestamp() WHERE id = $1`, id); err != nil {
			return err
		}
		return cancelQueued(ctx, tx, id)
	})
}

func cancelQueued(ctx context.Context, tx pgx.Tx, endpointID string) error {
	_, err := tx.Exec(ctx, `UPDATE deployment_webhook_deliveries
		SET state = 'cancelled', next_attempt_at = NULL, last_error_code = 'endpoint_changed'
		WHERE endpoint_id = $1 AND state IN ('pending', 'retrying')`, endpointID)
	return err
}
