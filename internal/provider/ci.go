package provider

import (
	"context"

	"husky/internal/domain"
)

type DeploymentRequest struct {
	OperationID  string
	RunID        string
	CandidateRef string
	CandidateSHA string
	Environment  domain.Environment
	// TargetEnvironment is set for a configured stage, whose environment name is
	// pinned in the request instead of resolved through the legacy board mapping.
	TargetEnvironment string
	ArtifactID        string // 派送既有候選或發版沿用已核准的產物時指定。
}

type CI interface {
	// StartDeployment 以 repo 與 OperationID 去重。同一識別碼須綁定同一份請求，
	// runner 部署前須核對有效請求、候選 SHA 與目標環境。
	StartDeployment(ctx context.Context, repo domain.RepositoryID, request DeploymentRequest) (domain.Pipeline, error)

	// LookupDeployment 以已保存的 OperationID 核對。只有確認外部操作未開始時，
	// 才可回傳 found=false 且 err=nil。查到操作但結果未明時回傳 unknown。
	// 只有證實預期 SHA 與產物部署至目標環境時，才回傳 succeeded 與 Evidence。
	LookupDeployment(ctx context.Context, repo domain.RepositoryID, operationID string) (attempt domain.DeploymentAttempt, found bool, err error)

	// ObserveEnvironment 核對實際目標及產物。nil, nil 表示確認是首次部署前的空環境，
	// 無法證實現行版本時回傳錯誤。
	ObserveEnvironment(ctx context.Context, repo domain.RepositoryID, environment domain.Environment) (*domain.DeploymentEvidence, error)
}

// TargetObserver resolves the actual configured GitLab environment without a
// legacy DEV/SIT/UAT/PROD mapping. A missing result confirms an empty target.
type TargetObserver interface {
	ObserveTarget(ctx context.Context, repo domain.RepositoryID, target string) (*domain.DeploymentEvidence, error)
}
