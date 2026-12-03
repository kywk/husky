package webhooks

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/store"
)

var (
	errNotRetryable  = errors.New("webhook delivery is not retryable")
	errInvalidCursor = errors.New("invalid webhook delivery cursor")
	errInvalidLimit  = errors.New("invalid webhook delivery page length")
)

type delivery struct {
	ID               string     `json:"id"`
	EventID          string     `json:"eventId"`
	Type             string     `json:"type"`
	EndpointRevision int64      `json:"endpointRevision"`
	State            string     `json:"state"`
	AttemptCount     int        `json:"attemptCount"`
	CreatedAt        time.Time  `json:"createdAt"`
	LastAttemptAt    *time.Time `json:"lastAttemptAt,omitempty"`
	NextAttemptAt    *time.Time `json:"nextAttemptAt,omitempty"`
	LastHTTPStatus   *int       `json:"lastHttpStatus,omitempty"`
	LastErrorCode    *string    `json:"lastErrorCode,omitempty"`
}

type deliveryPage struct {
	Items      []delivery `json:"items"`
	NextCursor string     `json:"nextCursor,omitempty"`
}

type deliveryCursor struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
}

func (s registry) cursorCipher(ctx context.Context) (cipher.AEAD, error) {
	var key []byte
	if err := s.pool.QueryRow(ctx, `SELECT secret FROM deployment_webhook_cursor_key WHERE singleton`).Scan(&key); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func parseCursor(codec cipher.AEAD, raw string, binding []byte) (deliveryCursor, error) {
	var cursor deliveryCursor
	if len(raw) > 256 {
		return cursor, errInvalidCursor
	}
	body, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil {
		return cursor, errInvalidCursor
	}
	data, err := codec.Open(nil, nil, body, binding)
	if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.At.IsZero() || !validID(cursor.ID) {
		return cursor, errInvalidCursor
	}
	return cursor, nil
}

const deliveryFields = `d.id, d.event_id, ev.type, d.endpoint_revision, d.state, d.attempt_count,
	d.created_at, d.last_attempt_at, d.next_attempt_at, d.last_http_status, d.last_error_code`

func deliveryScan(d *delivery) []any {
	return []any{&d.ID, &d.EventID, &d.Type, &d.EndpointRevision, &d.State, &d.AttemptCount,
		&d.CreatedAt, &d.LastAttemptAt, &d.NextAttemptAt, &d.LastHTTPStatus, &d.LastErrorCode}
}

func (s registry) deliveries(ctx context.Context, target scope, endpointID, subjectID, rawLimit, rawCursor string) (deliveryPage, error) {
	page := deliveryPage{Items: []delivery{}}
	endpoint, err := getEndpoint(ctx, s.pool, target, endpointID, true)
	if err != nil {
		return page, err
	}
	limit := 25
	if rawLimit != "" {
		limit, err = strconv.Atoi(rawLimit)
		if err != nil || limit < 1 || limit > 100 {
			return page, errInvalidLimit
		}
	}
	binding, _ := json.Marshal([]string{"webhook-deliveries-v1", subjectID,
		target.workspaceID, target.boardID, target.targetID, endpoint.ID, strconv.Itoa(limit)})
	var codec cipher.AEAD
	var cursor deliveryCursor
	var after *string
	if rawCursor != "" {
		codec, err = s.cursorCipher(ctx)
		if err != nil {
			return page, err
		}
		cursor, err = parseCursor(codec, rawCursor, binding)
		if err != nil {
			return page, err
		}
		after = &cursor.ID
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+deliveryFields+`
		FROM deployment_webhook_deliveries d JOIN deployment_webhook_events ev ON ev.id = d.event_id
		WHERE d.endpoint_id = $1 AND ($2::uuid IS NULL OR (d.created_at, d.id) < ($3, $2::uuid))
		ORDER BY d.created_at DESC, d.id DESC LIMIT $4
	`, endpointID, after, cursor.At, limit+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var item delivery
		if err := rows.Scan(deliveryScan(&item)...); err != nil {
			return page, err
		}
		item.normalizeTimes()
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		last := page.Items[limit-1]
		body, err := json.Marshal(deliveryCursor{ID: last.ID, At: last.CreatedAt})
		if err != nil {
			return page, err
		}
		if codec == nil {
			codec, err = s.cursorCipher(ctx)
			if err != nil {
				return page, err
			}
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString(codec.Seal(nil, nil, body, binding))
	}
	return page, nil
}

func (s registry) retry(ctx context.Context, target scope, endpointID, deliveryID string) (delivery, error) {
	var d delivery
	if !validID(deliveryID) {
		return d, store.ErrNotFound
	}
	err := s.change(ctx, target, func(tx pgx.Tx, targetEnv string) error {
		endpoint, err := getEndpoint(ctx, tx, target, endpointID, true)
		if err != nil {
			return err
		}
		var eventEnv string
		if err := tx.QueryRow(ctx, `
			SELECT `+deliveryFields+`, ev.target_environment
			FROM deployment_webhook_deliveries d JOIN deployment_webhook_events ev ON ev.id = d.event_id
			WHERE d.endpoint_id = $1 AND d.id = $2 FOR UPDATE OF d
		`, endpointID, deliveryID).Scan(append(deliveryScan(&d), &eventEnv)...); err != nil {
			return notFound(err)
		}
		if !endpoint.Enabled || endpoint.Revision != d.EndpointRevision || targetEnv != eventEnv {
			return errNotRetryable
		}
		switch d.State {
		case "pending", "retrying", "sending":
			return nil
		case "failed":
			return tx.QueryRow(ctx, `UPDATE deployment_webhook_deliveries
				SET state = 'pending', next_attempt_at = clock_timestamp(), cycle_attempts = 0
				WHERE id = $1 RETURNING state, next_attempt_at`, deliveryID).Scan(&d.State, &d.NextAttemptAt)
		default:
			return errNotRetryable
		}
	})
	d.normalizeTimes()
	return d, err
}

func (d *delivery) normalizeTimes() {
	d.CreatedAt = d.CreatedAt.UTC()
	for _, value := range []*time.Time{d.LastAttemptAt, d.NextAttemptAt} {
		if value != nil {
			*value = value.UTC()
		}
	}
}
