package release

import (
	"context"

	"husky/internal/domain"
)

type ancestry interface {
	IsAncestor(ctx context.Context, repo domain.RepositoryID, ancestor, descendant string) (bool, error)
}

type mainAction int

const (
	applyMain mainAction = iota
	mainAlreadyApplied
	revalidateMain
)

func decideMain(ctx context.Context, git ancestry, repo domain.RepositoryID, j job, current string) (mainAction, error) {
	if current == j.candidate.Snapshot.BaseSHA {
		return applyMain, nil
	}
	if j.phase != phaseApplyingMain || current == "" {
		return revalidateMain, nil
	}
	if current == j.candidate.Approval.SHA {
		return mainAlreadyApplied, nil
	}
	// Only a job that persisted its update intent may recover using main history.
	containsCandidate, err := git.IsAncestor(ctx, repo, j.candidate.Approval.SHA, current)
	if containsCandidate && err == nil {
		return mainAlreadyApplied, nil
	}
	return revalidateMain, err
}
