package release

import (
	"errors"
	"time"

	"husky/internal/domain"
)

type Selection struct {
	RunID      string `json:"runId"`
	ArtifactID string `json:"artifactId"`
}

type PublishRequest struct {
	Selection
	ApprovalID string `json:"approvalId,omitempty"`
	// RollbackAcknowledgement 在有退版保留時必填。
	RollbackAcknowledgement *RollbackAcknowledgement `json:"rollbackAcknowledgement,omitempty"`
	// FreezeOverride 只接受凍結期內的 hotfix 批次。
	FreezeOverride *FreezeOverrideRequest `json:"freezeOverride,omitempty"`
}

type RollbackAcknowledgement struct {
	HoldID string `json:"holdId"`
	Note   string `json:"note"`
}

type FreezeOverrideRequest struct {
	Reason string `json:"reason"`
}

// FreezeOverride 記錄發版時覆寫的凍結期與理由。
type FreezeOverride struct {
	FreezeID string `json:"freezeId"`
	Reason   string `json:"reason"`
}

// Policy 是發版要求當下生效的治理政策，隨候選快照固定。
type Policy struct {
	SecondApproverRequired  bool                     `json:"secondApproverRequired"`
	RollbackAcknowledgement *RollbackAcknowledgement `json:"rollbackAcknowledgement,omitempty"`
	FreezeOverride          *FreezeOverride          `json:"freezeOverride,omitempty"`
}

type Approval struct {
	ID            string           `json:"id"`
	BoardID       string           `json:"boardId"`
	ReleaseListID string           `json:"releaseListId"`
	ReleaseKey    string           `json:"releaseKey"`
	RunID         string           `json:"runId"`
	SHA           string           `json:"sha"`
	ArtifactID    string           `json:"artifactId"`
	ActorID       string           `json:"actorId"`
	ApprovedAt    time.Time        `json:"approvedAt"`
	Batch         *BatchBinding    `json:"batch,omitempty"`
	Targets       *approvedTargets `json:"targetConfigs,omitempty"`
}

type approvedTargets struct {
	Verification *domain.TargetConfig `json:"verification"`
	Production   *domain.TargetConfig `json:"production,omitempty"`
}

func (targets *approvedTargets) compatible(current *approvedTargets) bool {
	if targets == nil {
		// Pre-upgrade approvals and jobs used the default CI protocol.
		return defaultCI(current.Verification, domain.TriggerAfterMerge) &&
			(current.Production == nil || defaultCI(current.Production, domain.TriggerApprovalOnly))
	}
	return targets.Verification.Compatible(current.Verification) && targets.Production.Compatible(current.Production)
}

func defaultCI(target *domain.TargetConfig, trigger domain.TriggerMode) bool {
	return target != nil && target.CI.Matches(domain.TargetCI{TriggerMode: trigger})
}

type PublishStatus string

const (
	Queued               PublishStatus = "queued"
	Publishing           PublishStatus = "publishing"
	Retryable            PublishStatus = "retryable"
	RevalidationRequired PublishStatus = "revalidation_required"
	Succeeded            PublishStatus = "succeeded"
	Abandoned            PublishStatus = "abandoned"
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
	Policy        *Policy          `json:"policy,omitempty"`
	// Abandonable 表示目前可放棄這次正式部署。
	Abandonable bool `json:"abandonable,omitempty"`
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
	UATDeployment        domain.DeploymentEvidence  `json:"uatDeployment"`
	ProductionDeployment *domain.DeploymentEvidence `json:"productionDeployment,omitempty"`
	Policy               *Policy                    `json:"policy,omitempty"`
}

type problem struct {
	Code   string
	Reason string
}

func (e *problem) Error() string { return e.Reason }

var (
	errLeaseLost        = errors.New("publish job lease lost")
	errCandidateChanged = &problem{"candidate_changed", "Release 內容已變更，請重新組版、部署 UAT 並核准。"}
	errMainChanged      = &problem{"main_changed", "基底分支已變更，請重新組版、部署 UAT 並核准。"}
	errUATNotCurrent    = &problem{"uat_not_current", "UAT 目前無法確認這個候選及產物。"}
	errApprovalRequired = &problem{"approval_required", "找不到這個候選及產物的 UAT 核准。"}
	errPublishing       = &problem{"release_publishing", "此 repo 仍有發版工作，請先完成該工作。"}
	errArchived         = &problem{"release_archived", "這個 release 已封存。"}
	errSecondApprover   = &problem{"second_approver_required",
		"此看板要求核准者與發版者不同。你是這個候選的核准者，請由另一位成員發版或續作，或由另一位成員核准後再發版。"}
	errOverrideSecondApprover = &problem{"second_approver_required",
		"凍結期覆寫要求核准者與發版者不同。你是這個候選的核准者，請由另一位成員發版或續作，或由另一位成員核准後再發版。"}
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
	phaseAbandoned    phase = "abandoned"
)

// The job holds every input required to resume after main has been updated,
// even if UAT, the source branches, or the fixed release ref have moved.
type candidate struct {
	Approval              Approval                  `json:"approval"`
	Snapshot              domain.RunSnapshot        `json:"snapshot"`
	UATDeployment         domain.DeploymentEvidence `json:"uatDeployment"`
	BaseRef               string                    `json:"baseRef"`
	ProductionEnvironment string                    `json:"productionEnvironment"`
	// Policy 在升級前建立的工作為 nil。
	Policy *Policy `json:"policy,omitempty"`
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
	result.Policy = j.candidate.Policy
	result.Abandonable = j.abandonable()
	if len(j.deployments) > 0 {
		result.Pipeline = j.deployments[len(j.deployments)-1].Pipeline
	}
	switch {
	case j.phase == phaseComplete:
		result.Status = Succeeded
		result.ArchiveID = j.ID
	case j.phase == phaseRevalidation:
		result.Status = RevalidationRequired
	case j.phase == phaseAbandoned:
		result.Status = Abandoned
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
	proof := j.candidate.UATDeployment
	if productionEvidence != nil {
		proof = *productionEvidence
	}
	cards := append([]domain.CardSnapshot{}, j.candidate.Snapshot.Cards...)
	return Archive{
		ID: j.ID, ListID: j.ReleaseListID, ReleaseKey: j.candidate.Approval.ReleaseKey,
		RunID: j.RunID, Cards: cards, BaseSHA: j.candidate.Snapshot.BaseSHA,
		CandidateSHA: j.candidate.Approval.SHA, MainSHA: j.MainSHA, ArtifactID: j.ArtifactID,
		Approval: j.candidate.Approval, PublishedBy: j.RequestedBy, PublishedAt: at,
		Pipeline: proof.Pipeline, DeploymentID: proof.DeploymentID, UATDeployment: j.candidate.UATDeployment,
		ProductionDeployment: productionEvidence, Policy: j.candidate.Policy,
	}
}
