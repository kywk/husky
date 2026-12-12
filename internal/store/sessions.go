package store

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
)

const sessionTokenSize = 32

func (s *Store) CreateSession(ctx context.Context, identity domain.ExternalIdentity, lifetime time.Duration) (string, domain.Session, error) {
	if strings.TrimSpace(identity.Issuer) == "" || strings.TrimSpace(identity.Subject) == "" {
		return "", domain.Session{}, fmt.Errorf("%w: issuer and subject are required", ErrInvalid)
	}
	if lifetime < time.Microsecond {
		return "", domain.Session{}, fmt.Errorf("%w: session lifetime must be at least one microsecond", ErrInvalid)
	}

	var key [sessionTokenSize]byte
	rand.Read(key[:])
	digest := sha256.Sum256(key[:])
	session := domain.Session{User: domain.NamedUser{DisplayName: identity.DisplayName, Email: identity.Email}}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		userID, err := bindNamedUser(ctx, tx, identity)
		if err != nil {
			return err
		}
		session.User.ID = userID
		return tx.QueryRow(ctx, `
			INSERT INTO user_sessions (token_digest, user_id, expires_at)
			VALUES ($1, $2, statement_timestamp() + $3::bigint * interval '1 microsecond')
			RETURNING expires_at`, digest[:], userID, lifetime.Microseconds()).Scan(&session.ExpiresAt)
	})
	if err != nil {
		return "", domain.Session{}, err
	}
	session.ExpiresAt = session.ExpiresAt.UTC()
	session.CSRFToken = sessionCSRFToken(key[:])
	return base64.RawURLEncoding.EncodeToString(key[:]), session, nil
}

func (s *Store) LookupSession(ctx context.Context, token string) (domain.Session, error) {
	key := decodeSessionToken(token)
	if key == nil {
		return domain.Session{}, provider.ErrInvalidSession
	}
	digest := sha256.Sum256(key)
	var session domain.Session
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.display_name, u.email, s.expires_at
		FROM user_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_digest = $1 AND s.revoked_at IS NULL
		  AND s.expires_at > statement_timestamp() AND u.disabled_at IS NULL`, digest[:]).
		Scan(&session.User.ID, &session.User.DisplayName, &session.User.Email, &session.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Session{}, provider.ErrInvalidSession
	}
	if err != nil {
		return domain.Session{}, err
	}
	session.ExpiresAt = session.ExpiresAt.UTC()
	session.CSRFToken = sessionCSRFToken(key)
	return session, nil
}

func (s *Store) RevokeSession(ctx context.Context, token string) error {
	key := decodeSessionToken(token)
	if key == nil {
		return nil
	}
	digest := sha256.Sum256(key)
	_, err := s.pool.Exec(ctx, `
		UPDATE user_sessions SET revoked_at = clock_timestamp()
		WHERE token_digest = $1 AND revoked_at IS NULL`, digest[:])
	return err
}

// RevokeUserSessions 撤銷目前已簽發的工作階段。啟用中的使用者仍可重新登入。
func (s *Store) RevokeUserSessions(ctx context.Context, userID string) error {
	return s.revokeUserSessions(ctx, userID, false)
}

// DisableUser 停用使用者並在同一筆交易撤銷其工作階段。
func (s *Store) DisableUser(ctx context.Context, userID string) error {
	return s.revokeUserSessions(ctx, userID, true)
}

func (s *Store) revokeUserSessions(ctx context.Context, userID string, disable bool) error {
	if !uuidPattern.MatchString(userID) {
		return ErrNotFound
	}
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		// 與登入共用使用者列鎖。取得鎖後再更新工作階段，納入剛提交的登入。
		var lockedID string
		if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&lockedID); err != nil {
			return notFound(err)
		}
		if disable {
			if _, err := tx.Exec(ctx, `UPDATE users SET disabled_at = clock_timestamp()
				WHERE id = $1 AND disabled_at IS NULL`, lockedID); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE user_sessions SET revoked_at = clock_timestamp()
			WHERE user_id = $1 AND revoked_at IS NULL`, lockedID)
		return err
	})
}

func decodeSessionToken(token string) []byte {
	if len(token) != base64.RawURLEncoding.EncodedLen(sessionTokenSize) {
		return nil
	}
	key, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(key) != sessionTokenSize {
		return nil
	}
	return key
}

func sessionCSRFToken(key []byte) string {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("husky/session/csrf/v1"))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
