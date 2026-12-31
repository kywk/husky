package domain

import (
	"time"

	"husky/internal/message"
)

type Environment string

const (
	EnvDEV  Environment = "DEV"
	EnvSIT  Environment = "SIT"
	EnvUAT  Environment = "UAT"
	EnvPROD Environment = "PROD"
)

type Pipeline struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// RoutingObservation records a controller reading taken by the deployment job.
type RoutingObservation struct {
	Controller string    `json:"controller"`
	ReceiptID  string    `json:"receiptId"`
	WeightBPS  int       `json:"weightBps"`
	ObservedAt time.Time `json:"observedAt"`
}

// DeploymentEvidence 保存從外部核實的部署事實，包括實際 SHA、環境及不可變產物。
type DeploymentEvidence struct {
	Environment  Environment         `json:"environment"`
	SHA          string              `json:"sha"`
	ArtifactID   string              `json:"artifactId"`
	Pipeline     Pipeline            `json:"pipeline"`
	DeploymentID string              `json:"deploymentId"`
	DeployedAt   time.Time           `json:"deployedAt"`
	Routing      *RoutingObservation `json:"routing,omitempty"`
}

type DeploymentStatus string

const (
	DeploymentPending   DeploymentStatus = "pending"
	DeploymentDeploying DeploymentStatus = "deploying"
	DeploymentSucceeded DeploymentStatus = "succeeded"
	DeploymentCIFailed  DeploymentStatus = "ci_failed"
	DeploymentFailed    DeploymentStatus = "deployment_failed"
	DeploymentUnknown   DeploymentStatus = "unknown"
)

// DeploymentAttempt 的 OperationID 必須在呼叫 CI 前保存。
// Pipeline 與 DeploymentID 可先記錄，核實成功後填入 Evidence。
type DeploymentAttempt struct {
	OperationID  string              `json:"operationId"`
	Status       DeploymentStatus    `json:"status"`
	Pipeline     *Pipeline           `json:"pipeline,omitempty"`
	DeploymentID string              `json:"deploymentId,omitempty"`
	StartedAt    time.Time           `json:"startedAt"`
	FinishedAt   *time.Time          `json:"finishedAt,omitempty"`
	Evidence     *DeploymentEvidence `json:"evidence,omitempty"`
	message.Message
}

type DeploymentVersion struct {
	RunID      string `json:"runId"`
	ListID     string `json:"listId"`
	ReleaseKey string `json:"releaseKey,omitempty"`
	DeploymentEvidence
}

type ActiveDeployment struct {
	RunID        string    `json:"runId"`
	ListID       string    `json:"listId"`
	ReleaseKey   string    `json:"releaseKey,omitempty"`
	CandidateSHA string    `json:"candidateSha"`
	StartedAt    time.Time `json:"startedAt"`
	Pipeline     *Pipeline `json:"pipeline,omitempty"`
}

// QueuedRebuild 辨識尚待執行的列表修訂版。領取後才建立組版快照。
type QueuedRebuild struct {
	ListID       string    `json:"listId"`
	ReleaseKey   string    `json:"releaseKey,omitempty"`
	ListRevision Revision  `json:"listRevision"`
	ReadyAt      time.Time `json:"readyAt"`
}

type EnvironmentState string

const (
	EnvironmentEmpty     EnvironmentState = "empty"
	EnvironmentConfirmed EnvironmentState = "confirmed"
	EnvironmentDeploying EnvironmentState = "deploying"
	EnvironmentUnknown   EnvironmentState = "unknown"
)

// EnvironmentStatus 在部署中保留先前確認的 Current。實況不明時 Current
// 為 nil，LastSuccessful 與待核對的 Active 依既有紀錄保留。
type EnvironmentStatus struct {
	State          EnvironmentState   `json:"state"`
	Current        *DeploymentVersion `json:"current"`
	LastSuccessful *DeploymentVersion `json:"lastSuccessful"`
	Active         *ActiveDeployment  `json:"active"`
	Queue          []QueuedRebuild    `json:"queue"`
	WaitingReason  string             `json:"waitingReason,omitempty"`
	// 等待原因的代碼與參數，供其他語言的介面翻譯。
	WaitingReasonCode   string            `json:"waitingReasonCode,omitempty"`
	WaitingReasonParams map[string]string `json:"waitingReasonParams,omitempty"`
}
