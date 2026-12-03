package domain

import "time"

type RunStatus string

const (
	RunQueued                 RunStatus = "queued"
	RunMerging                RunStatus = "merging"
	RunBlocked                RunStatus = "blocked"
	RunDeploying              RunStatus = "deploying"
	RunAwaitingReconciliation RunStatus = "awaiting_reconciliation"
	RunRefSyncPending         RunStatus = "ref_sync_pending"
	RunSucceeded              RunStatus = "succeeded"
	RunFailed                 RunStatus = "failed"
	RunSuperseded             RunStatus = "superseded"
)

type UpstreamSnapshot struct {
	RunID        string `json:"runId"`
	DeploymentID string `json:"deploymentId"`
	SHA          string `json:"sha"`
}

type CardSnapshot struct {
	CardID        string `json:"cardId"`
	BranchRef     string `json:"branchRef"`
	TicketKey     string `json:"ticketKey,omitempty"`
	SHA           string `json:"sha"`
	BranchPresent bool   `json:"branchPresent"`
}

// RunSnapshot 建立後即固定。Upstream 為 nil 表示本次從基底直接合併卡片。
// Cards 依組版順序保存，來源分支消失時仍保留最後已知 SHA。
type RunSnapshot struct {
	ListRevision Revision          `json:"listRevision"`
	BaseSHA      string            `json:"baseSha"`
	Upstream     *UpstreamSnapshot `json:"upstream,omitempty"`
	Cards        []CardSnapshot    `json:"cards"`
}

type MergeStepKind string

const (
	StepUpstream MergeStepKind = "upstream"
	StepCard     MergeStepKind = "card"
)

type MergeStepStatus string

const (
	StepPending       MergeStepStatus = "pending"
	StepMerged        MergeStepStatus = "merged"
	StepConflict      MergeStepStatus = "conflict"
	StepMissingBranch MergeStepStatus = "missing_branch"
	StepFailed        MergeStepStatus = "failed"
)

// MergeStep 先列上游，再依快照順序列卡片。卡片步驟須提供 CardID。
type MergeStep struct {
	Kind          MergeStepKind   `json:"kind"`
	CardID        string          `json:"cardId,omitempty"`
	InputSHA      string          `json:"inputSha"`
	Status        MergeStepStatus `json:"status"`
	ResultSHA     string          `json:"resultSha,omitempty"`
	ConflictFiles []string        `json:"conflictFiles,omitempty"`
}

// Run 的來源、環境、預覽 ref 與快照自建立起固定。
// CandidateSHA 在全部步驟完成後設定。Deployments 依嘗試順序追加。
type Run struct {
	ID                    string              `json:"id"`
	BoardID               string              `json:"boardId"`
	ListID                string              `json:"listId"`
	ReleaseKey            string              `json:"releaseKey,omitempty"`
	Environment           Environment         `json:"environment"`
	CreatedAt             time.Time           `json:"createdAt"`
	Snapshot              RunSnapshot         `json:"snapshot"`
	PreviewRef            string              `json:"previewRef"`
	SuccessRef            string              `json:"successRef,omitempty"`
	CandidateSHA          string              `json:"candidateSha,omitempty"`
	Status                RunStatus           `json:"status"`
	Steps                 []MergeStep         `json:"steps"`
	Deployments           []DeploymentAttempt `json:"deployments"`
	Reason                string              `json:"reason,omitempty"`
	LineID                string              `json:"lineId,omitempty"`
	StageID               string              `json:"stageId,omitempty"`
	TargetID              string              `json:"targetId,omitempty"`
	TargetEnvironment     string              `json:"targetEnvironment,omitempty"`
	ConfigurationRevision int64               `json:"configurationRevision,omitempty"`
	CandidateID           string              `json:"candidateId,omitempty"`
	ArtifactID            string              `json:"artifactId,omitempty"`
	TargetConfig          *TargetConfig       `json:"targetConfig,omitempty"`
}
