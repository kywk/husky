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
	BoardID          string                  `json:"boardId"`
	Repository       domain.Repository       `json:"repository"`
	BranchRef        string                  `json:"branchRef"`
	CardID           string                  `json:"cardId,omitempty"`
	ListKind         domain.ListKind         `json:"listKind,omitempty"`
	ReleaseKey       string                  `json:"releaseKey,omitempty"`
	RunID            string                  `json:"runId,omitempty"`
	RunStatus        domain.RunStatus        `json:"runStatus,omitempty"`
	StepStatus       domain.MergeStepStatus  `json:"stepStatus,omitempty"`
	FailedStep       *domain.MergeStep       `json:"failedStep,omitempty"`
	DeploymentStatus domain.DeploymentStatus `json:"deploymentStatus,omitempty"`
	Pipeline         *domain.Pipeline        `json:"pipeline,omitempty"`
	Reason           string                  `json:"reason,omitempty"`
	Archives         []archiveReference      `json:"archives"`
}

func (entry *ticketEntry) setRun(run domain.Run) {
	entry.RunID = run.ID
	entry.RunStatus = run.Status
	entry.Reason = run.Reason
	for index, step := range run.Steps {
		if step.Kind == domain.StepCard && step.CardID == entry.CardID {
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
