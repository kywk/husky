package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
)

// NamedUserByID 查詢稽核紀錄使用的個人資料，含已停用的具名使用者。
func (s *Store) NamedUserByID(ctx context.Context, userID string) (domain.NamedUser, error) {
	if !uuidPattern.MatchString(userID) {
		return domain.NamedUser{}, ErrNotFound
	}
	var user domain.NamedUser
	err := s.pool.QueryRow(ctx, `SELECT id, display_name, email FROM users WHERE id = $1`, userID).
		Scan(&user.ID, &user.DisplayName, &user.Email)
	return user, notFound(err)
}

func bindNamedUser(ctx context.Context, tx pgx.Tx, identity domain.ExternalIdentity) (string, error) {
	// 序列化同一綁定的首次登入。雜湊可能共用同一個鎖，資料列以原值查找。
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`, identity.Issuer, identity.Subject); err != nil {
		return "", err
	}

	var userID string
	var disabled bool
	err := tx.QueryRow(ctx, `
		SELECT u.id, u.disabled_at IS NOT NULL
		FROM user_identities i JOIN users u ON u.id = i.user_id
		WHERE i.issuer = $1 AND i.subject = $2
		FOR UPDATE OF u`, identity.Issuer, identity.Subject).Scan(&userID, &disabled)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		err = tx.QueryRow(ctx, `
			WITH new_user AS (
				INSERT INTO users (display_name, email) VALUES ($3, $4) RETURNING id
			)
			INSERT INTO user_identities (issuer, subject, user_id)
			SELECT $1, $2, id FROM new_user
			RETURNING user_id`, identity.Issuer, identity.Subject, identity.DisplayName, identity.Email).Scan(&userID)
	case err != nil:
		return "", err
	case disabled:
		return "", provider.ErrUserDisabled
	default:
		_, err = tx.Exec(ctx, `UPDATE users SET display_name = $2, email = $3 WHERE id = $1`,
			userID, identity.DisplayName, identity.Email)
	}
	return userID, err
}
