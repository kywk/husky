package store

import (
	"context"
	"time"
)

// DeleteStaleSessions 刪除到期或撤銷已超過保留期的工作階段，單次至多 limit 筆。
// 署名資料在 users，不受影響。
func (s *Store) DeleteStaleSessions(ctx context.Context, retention time.Duration, limit int) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM user_sessions WHERE token_digest IN (
			SELECT token_digest FROM user_sessions
			WHERE LEAST(expires_at, revoked_at) < statement_timestamp() - $1::bigint * interval '1 microsecond'
			LIMIT $2 FOR UPDATE SKIP LOCKED)`, retention.Microseconds(), limit)
	return tag.RowsAffected(), err
}
