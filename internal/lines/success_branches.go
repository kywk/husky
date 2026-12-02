package lines

import "husky/internal/store"

func (t Topology) SuccessBranches() []store.TargetSuccessBranch {
	branches := make([]store.TargetSuccessBranch, 0, len(t.Targets))
	for _, target := range t.Targets {
		if target.SuccessBranch != "" {
			branches = append(branches, store.TargetSuccessBranch{
				ID: target.ID, Environment: target.Environment, SuccessBranch: target.SuccessBranch,
			})
		}
	}
	return branches
}

// ValidateSuccessBranches checks the shared topology and repo-branch rules for
// both workspace templates and deployment lines.
func ValidateSuccessBranches(t Topology, baseBranch string, ticketPatterns ...string) error {
	branches := t.SuccessBranches()
	if len(branches) == 0 {
		return nil
	}
	configured := make(map[string]bool, len(branches))
	for _, branch := range branches {
		configured[branch.ID] = true
	}
	for _, line := range t.Lines {
		for _, stage := range line.Stages {
			if stage.Kind == release && configured[stage.TargetID] {
				return invalid("formal release target %q cannot configure successBranch", stage.TargetID)
			}
		}
	}
	return store.ValidateSuccessBranches(branches, baseBranch, ticketPatterns...)
}
