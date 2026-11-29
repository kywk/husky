package provider

import (
	"context"
	"net/http"

	"husky/internal/domain"
)

type Identity interface {
	Authenticate(request *http.Request) (domain.Subject, error)
}

type CardMoveScope struct {
	WorkspaceID string
	BoardID     string
	CardID      string
	FromListID  string
	ToListID    string
	FromLineID  string
	FromStageID string
	ToLineID    string
	ToStageID   string
}

// Authorization 使用服務端解析出的資源範圍。一般成員須同時通過 workspace
// 成員與 repo 讀取檢查，移卡另套用卡片策略。Repo 可見性以主體的權限判斷。
type Authorization interface {
	IsWorkspaceMember(ctx context.Context, subject domain.Subject, workspaceID string) (bool, error)
	CanReadRepository(ctx context.Context, subject domain.Subject, workspaceID string, repo domain.RepositoryID) (bool, error)
	CanMoveCard(ctx context.Context, subject domain.Subject, scope CardMoveScope) (bool, error)
}
