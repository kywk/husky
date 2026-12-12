package board

import (
	"strings"
	"unicode"

	"husky/internal/domain"
)

type archiveReference struct {
	ID         string `json:"id"`
	ReleaseKey string `json:"releaseKey"`
}

type ticketEntry struct {
	domain.TicketFields
	BoardID     string             `json:"boardId"`
	Repository  domain.Repository  `json:"repository"`
	BranchRef   string             `json:"branchRef"`
	CardID      string             `json:"cardId,omitempty"`
	ListKind    domain.ListKind    `json:"listKind,omitempty"`
	ReleaseKey  string             `json:"releaseKey,omitempty"`
	Assignments []ticketAssignment `json:"assignments"`
	Archives    []archiveReference `json:"archives"`
	ticketRunProgress
}

type ticketAssignment struct {
	ID            string                  `json:"id"`
	LineID        string                  `json:"lineId"`
	LineName      string                  `json:"lineName"`
	StageID       string                  `json:"stageId"`
	StageName     string                  `json:"stageName"`
	TargetID      string                  `json:"targetId,omitempty"`
	TargetName    string                  `json:"targetName,omitempty"`
	ReleaseListID string                  `json:"releaseListId,omitempty"`
	ReleaseKey    string                  `json:"releaseKey,omitempty"`
	TargetState   domain.EnvironmentState `json:"targetState,omitempty"`
	Pending       bool                    `json:"pending,omitempty"`
	LatestRun     *ticketRunProgress      `json:"latestRun,omitempty"`
	Current       *ticketCandidateProof   `json:"current,omitempty"`
	LastConfirmed *ticketCandidateProof   `json:"lastConfirmed,omitempty"`
}

type ticketCandidateProof struct {
	RunID   string `json:"runId"`
	CardSHA string `json:"cardSha"`
	domain.DeploymentEvidence
}

type ticketRunProgress struct {
	RunID            string                  `json:"runId,omitempty"`
	RunStatus        domain.RunStatus        `json:"runStatus,omitempty"`
	CandidateSHA     string                  `json:"candidateSha,omitempty"`
	StepStatus       domain.MergeStepStatus  `json:"stepStatus,omitempty"`
	FailedStep       *domain.MergeStep       `json:"failedStep,omitempty"`
	DeploymentStatus domain.DeploymentStatus `json:"deploymentStatus,omitempty"`
	Pipeline         *domain.Pipeline        `json:"pipeline,omitempty"`
	Reason           string                  `json:"reason,omitempty"`
}

func (entry *ticketRunProgress) setRun(cardID string, run domain.Run) {
	entry.RunID = run.ID
	entry.RunStatus = run.Status
	entry.CandidateSHA = run.CandidateSHA
	entry.Reason = run.Reason
	for index, step := range run.Steps {
		if step.Kind == domain.StepCard && step.CardID == cardID {
			entry.StepStatus = step.Status
		}
		switch step.Status {
		case domain.StepConflict, domain.StepMissingBranch, domain.StepFailed:
			if entry.FailedStep == nil {
				entry.FailedStep = &run.Steps[index]
			}
		}
	}
	if len(run.Deployments) == 0 {
		return
	}
	attempt := run.Deployments[len(run.Deployments)-1]
	entry.DeploymentStatus = attempt.Status
	entry.Pipeline = attempt.Pipeline
	if attempt.Evidence != nil {
		entry.Pipeline = &attempt.Evidence.Pipeline
	}
	if entry.Reason == "" {
		entry.Reason = attempt.Reason
	}
}

// A release key becomes one component of a preview and a permanent Git ref.
func validReleaseKey(key string) bool {
	if key == "" || len(key) > 255 || strings.HasPrefix(key, ".") || strings.HasSuffix(key, ".") ||
		strings.HasSuffix(key, ".lock") || strings.Contains(key, "..") || strings.Contains(key, "@{") {
		return false
	}
	return strings.IndexFunc(key, func(char rune) bool {
		return unicode.IsControl(char) || unicode.IsSpace(char) || strings.ContainsRune("/~^:?*[\\", char)
	}) == -1
}
