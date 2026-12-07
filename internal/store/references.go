package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ConnectionReference 是使用中連線引用的 GitLab 網址與伺服器參照名稱。
type ConnectionReference struct {
	BaseURL, CredentialRef, WebhookSecretRef string
}

// ConnectionReferences 供升級前檢查白名單，只讀取參照名稱。
func (s *Store) ConnectionReferences(ctx context.Context) ([]ConnectionReference, error) {
	rows, err := s.pool.Query(ctx, `SELECT i.base_url, c.credential_ref, c.webhook_secret_ref
		FROM connections c JOIN provider_instances i ON i.id = c.instance_id
		WHERE EXISTS (SELECT 1 FROM repositories r WHERE r.connection_id = c.id)
		OR EXISTS (SELECT 1 FROM workspace_gitlab_settings g WHERE g.connection_id = c.id)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ConnectionReference])
}
