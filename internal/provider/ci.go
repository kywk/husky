package provider

import (
	"context"

	"husky/internal/domain"
	"husky/internal/message"
)

type DeploymentRequest struct {
	OperationID  string
	RunID        string
	CandidateRef string
	CandidateSHA string
	Environment  domain.Environment
	// TargetEnvironment pins a physical environment. Older dispatches may leave
	// it empty and use the legacy mapping for Environment.
	TargetEnvironment string
	ArtifactID        string // 派送既有候選或發版沿用已核准的產物時指定。
	TargetConfig      *domain.TargetConfig
	// Intent 空白是一般部署；IntentRollback 表示重新部署既有產物。
	Intent string
}

const IntentRollback = "rollback"

type DispatchClaim struct {
	Request   DeploymentRequest
	Rejection DispatchRejection
}

// DispatchRejection 證明平台未建立 pipeline，且結果已依原操作持久化。
type DispatchRejection string

const (
	DispatchRejectedByWorkflow DispatchRejection = "workflow_filtered"
	DispatchRejectedByJobRules DispatchRejection = "jobs_filtered"
)

func (r DispatchRejection) Valid() bool {
	return r == DispatchRejectedByWorkflow || r == DispatchRejectedByJobRules
}

func (r DispatchRejection) Error() string { return r.Message().Reason }

// Message 回傳可翻譯的說明。
func (r DispatchRejection) Message() message.Message {
	switch r {
	case DispatchRejectedByWorkflow:
		return message.WorkflowFiltered
	case DispatchRejectedByJobRules:
		return message.JobsFiltered
	default:
		return message.DispatchRejected
	}
}

type CI interface {
	// StartDeployment 以 repo 與 OperationID 去重。同一識別碼須綁定同一份請求，
	// runner 部署前須核對有效請求、候選 SHA 與目標環境。
	// 明確未受理且已保存結果時回傳 DispatchRejection。
	StartDeployment(ctx context.Context, repo domain.RepositoryID, request DeploymentRequest) (domain.Pipeline, error)

	// LookupDeployment 以已保存的 OperationID 核對。只有確認外部操作未開始時，
	// 才可回傳 found=false 且 err=nil。查到操作但結果未明時回傳 unknown。
	// 只有證實預期 SHA 與產物部署至目標環境時，才回傳 succeeded 與 Evidence。
	// 已保存明確未受理結果時，重播同一個 DispatchRejection。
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
