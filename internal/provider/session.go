package provider

import (
	"context"
	"errors"
	"time"

	"husky/internal/domain"
)

var (
	ErrInvalidSession = errors.New("invalid session")
	ErrUserDisabled   = errors.New("user is disabled")
)

// SessionStore 供登入回呼、請求驗證及登出共用。
type SessionStore interface {
	// CreateSession 接受已驗證的 claims 與部署政策允許的效期，回傳 Cookie 用的 token。
	CreateSession(ctx context.Context, identity domain.OIDCIdentity, lifetime time.Duration) (token string, session domain.Session, err error)
	// LookupSession 對任何無效工作階段回傳 ErrInvalidSession。
	LookupSession(ctx context.Context, token string) (domain.Session, error)
	// RevokeSession 可重複呼叫，缺少或未知 token 視為已登出。
	RevokeSession(ctx context.Context, token string) error
}
