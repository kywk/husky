package provider

import (
	"context"
	"net/http"

	"husky/internal/domain"
)

type Branch struct {
	Ref string
	SHA string
}

type BranchPage struct {
	Branches   []Branch
	NextCursor string
}

// Repository 使用連線所配置的服務憑證。分支與 ref 均使用完整名稱。
type Repository interface {
	GetRepository(ctx context.Context, repo domain.RepositoryID) (domain.Repository, error)
	// ListBranches 以空 cursor 開始，直到讀到空的 NextCursor 才算完整巡檢。
	ListBranches(ctx context.Context, repo domain.RepositoryID, cursor string) (BranchPage, error)
	// LookupRef 回傳 found=false 且 err=nil 表示已確認此 ref 不存在。
	LookupRef(ctx context.Context, repo domain.RepositoryID, ref string) (sha string, found bool, err error)
}

type EventKind string

const (
	EventBranchPush EventKind = "branch_push"
	EventCI         EventKind = "ci"
)

// Event 以 Repository 與 ID 去重。分支事件用 Ref 回查現行 SHA，
// CI 事件以 PipelineID 喚醒核對流程。
type Event struct {
	ID         string
	Repository domain.RepositoryID
	Kind       EventKind
	Ref        string
	PipelineID string
}

// Webhook 驗證連線的 secret 及來源 project 綁定，再回傳正規化事件。
type Webhook interface {
	VerifyAndParse(ctx context.Context, connectionID string, headers http.Header, body []byte) (Event, error)
}
