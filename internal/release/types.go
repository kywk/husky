package release

import (
	"errors"
	"time"

	"husky/internal/domain"
)

const production = domain.Environment("PROD")

type Selection struct {
	RunID      string `json:"runId"`
	ArtifactID string `json:"artifactId"`
}

type PublishRequest struct {
	Selection
	ApprovalID string `json:"approvalId,omitempty"`
}

type Approval struct {
	ID            string    `json:"id"`
	BoardID       string    `json:"boardId"`
	ReleaseListID string    `json:"releaseListId"`
	ReleaseKey    string    `json:"releaseKey"`
	RunID         string    `json:"runId"`
	SHA           string    `json:"sha"`
	ArtifactID    string    `json:"artifactId"`
	ActorID       string    `json:"actorId"`
	ApprovedAt    time.Time `json:"approvedAt"`
}

type PublishStatus string

const (
	Queued               PublishStatus = "queued"
	Publishing           PublishStatus = "publishing"
	Retryable            PublishStatus = "retryable"
	RevalidationRequired PublishStatus = "revalidation_required"
	Succeeded            PublishStatus = "succeeded"
)

type Publish struct {
	ID            string           `json:"id"`
	ReleaseListID string           `json:"releaseListId"`
	BoardID       string           `json:"boardId"`
	RunID         string           `json:"runId"`
	ArtifactID    string           `json:"artifactId"`
	ApprovalID    string           `json:"approvalId"`
	Status        PublishStatus    `json:"status"`
	Code          string           `json:"code,omitempty"`
	Reason        string           `json:"reason,omitempty"`
	MainSHA       string           `json:"mainSha,omitempty"`
	ArchiveID     string           `json:"archiveId,omitempty"`
	Pipeline      *domain.Pipeline `json:"pipeline,omitempty"`
	RequestedBy   string           `json:"requestedBy"`
	RequestedAt   time.Time        `json:"requestedAt"`
}

// Archive is the complete release snapshot. Read it using an authorized board ID.
type Archive struct {
	ID                   string                     `json:"id"`
	ListID               string                     `json:"listId"`
	ReleaseKey           string                     `json:"releaseKey"`
	RunID                string                     `json:"runId"`
	Cards                []domain.CardSnapshot      `json:"cards"`
	BaseSHA              string                     `json:"baseSha"`
	CandidateSHA         string                     `json:"candidateSha"`
	MainSHA              string                     `json:"mainSha"`
	ArtifactID           string                     `json:"artifactId"`
	Approval             Approval                   `json:"approval"`
	PublishedBy          string                     `json:"publishedBy"`
	PublishedAt          time.Time                  `json:"publishedAt"`
	Pipeline             domain.Pipeline            `json:"pipeline"`
	DeploymentID         string                     `json:"deploymentId"`
	REGDeployment        domain.DeploymentEvidence  `json:"regDeployment"`
	ProductionDeployment *domain.DeploymentEvidence `json:"productionDeployment,omitempty"`
}

type problem struct {
	Code   string
	Reason string
}

func (e *problem) Error() string { return e.Reason }

var (
	errNotFound         = errors.New("release or publish job not found")
	errLeaseLost        = errors.New("publish job lease lost")
	errCandidateChanged = &problem{"candidate_changed", "Release 內容已變更，請重新組版、部署 REG 並核准。"}
	errMainChanged      = &problem{"main_changed", "基底分支已變更，請重新組版、部署 REG 並核准。"}
	errREGNotCurrent    = &problem{"reg_not_current", "REG 目前無法確認這個候選及產物。"}
	errApprovalRequired = &problem{"approval_required", "找不到這個候選及產物的 UAT 核准。"}
	errPublishing       = &problem{"release_publishing", "此 repo 仍有發版工作，請先完成該工作。"}
	errArchived         = &problem{"release_archived", "這個 release 已封存。"}
)

type phase string

const (
	phaseQueued       phase = "queued"
	phaseApplyingMain phase = "applying_main"
	phaseMainApplied  phase = "main_applied"
	phaseDeploying    phase = "deploying"
	phaseArchiving    phase = "archiving"
	phaseComplete     phase = "complete"
	phaseRevalidation phase = "revalidation_required"
)

// The job holds every input required to resume after main has been updated,
// even if REG, the source branches, or the fixed release ref have moved.
type candidate struct {
	Approval              Approval                  `json:"approval"`
	Snapshot              domain.RunSnapshot        `json:"snapshot"`
	REGDeployment         domain.DeploymentEvidence `json:"regDeployment"`
	BaseRef               string                    `json:"baseRef"`
	ProductionEnvironment string                    `json:"productionEnvironment"`
}

type job struct {
	Publish
	phase       phase
	candidate   candidate
	deployments []domain.DeploymentAttempt
	generation  int64
	nextAttempt *time.Time
}

func (j job) view() Publish {
	result := j.Publish
	if len(j.deployments) > 0 {
		result.Pipeline = j.deployments[len(j.deployments)-1].Pipeline
	}
	switch {
	case j.phase == phaseComplete:
		result.Status = Succeeded
		result.ArchiveID = j.ID
	case j.phase == phaseRevalidation:
		result.Status = RevalidationRequired
	case j.nextAttempt == nil:
		result.Status = Retryable
	case j.phase == phaseQueued:
		result.Status = Queued
	default:
		result.Status = Publishing
	}
	return result
}

func (j job) pinRef() string { return "refs/heads/preview/production/" + j.ID }

func (j job) archive(at time.Time, productionEvidence *domain.DeploymentEvidence) Archive {
	proof := j.candidate.REGDeployment
	if productionEvidence != nil {
		proof = *productionEvidence
	}
	cards := append([]domain.CardSnapshot{}, j.candidate.Snapshot.Cards...)
	return Archive{
		ID: j.ID, ListID: j.ReleaseListID, ReleaseKey: j.candidate.Approval.ReleaseKey,
		RunID: j.RunID, Cards: cards, BaseSHA: j.candidate.Snapshot.BaseSHA,
		CandidateSHA: j.candidate.Approval.SHA, MainSHA: j.MainSHA, ArtifactID: j.ArtifactID,
		Approval: j.candidate.Approval, PublishedBy: j.RequestedBy, PublishedAt: at,
		Pipeline: proof.Pipeline, DeploymentID: proof.DeploymentID, REGDeployment: j.candidate.REGDeployment,
		ProductionDeployment: productionEvidence,
	}
}
