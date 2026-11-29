package release

import "husky/internal/domain"

func matchesList(boardID string, list domain.List, run domain.Run) bool {
	if run.ID == "" || run.BoardID != boardID || run.ListID != list.ID || run.ReleaseKey != list.ReleaseKey ||
		list.Kind != domain.ListRelease || list.ReleaseKey == "" || run.Environment != domain.EnvUAT ||
		run.Snapshot.ListRevision != list.Revision || run.Snapshot.BaseSHA == "" || run.Snapshot.Upstream != nil ||
		run.CandidateSHA == "" {
		return false
	}
	return matchesCards(list.Cards, run.Snapshot.Cards)
}

func matchesCards(cards []domain.Card, snapshots []domain.CardSnapshot) bool {
	if len(snapshots) != len(cards) {
		return false
	}
	for i, card := range cards {
		snapshot := snapshots[i]
		if card.ID != snapshot.CardID || card.BranchRef != snapshot.BranchRef || card.TicketKey != snapshot.TicketKey ||
			card.SHA == "" || card.SHA != snapshot.SHA || !card.BranchPresent || !snapshot.BranchPresent {
			return false
		}
	}
	return true
}

func matchesFrozenList(j job, list domain.List) bool {
	return matchesList(j.BoardID, list, domain.Run{
		ID: j.RunID, BoardID: j.BoardID, ListID: j.ReleaseListID,
		ReleaseKey: j.candidate.Approval.ReleaseKey, Environment: domain.EnvUAT,
		CandidateSHA: j.candidate.Approval.SHA, Snapshot: j.candidate.Snapshot,
	})
}

func uatEvidence(run domain.Run, artifactID string, env domain.EnvironmentStatus) (domain.DeploymentEvidence, error) {
	return currentEvidence(run, artifactID, domain.EnvUAT, env)
}

func currentEvidence(run domain.Run, artifactID string, verification domain.Environment, env domain.EnvironmentStatus) (domain.DeploymentEvidence, error) {
	current := env.Current
	if env.State != domain.EnvironmentConfirmed || current == nil || env.Active != nil ||
		current.RunID != run.ID || current.ListID != run.ListID || current.ReleaseKey != run.ReleaseKey ||
		!matchesEvidence(&current.DeploymentEvidence, verification, run.CandidateSHA, artifactID) {
		return domain.DeploymentEvidence{}, errUATNotCurrent
	}
	if proof := successfulEvidence(run, current.DeploymentEvidence); proof != nil {
		return *proof, nil
	}
	return domain.DeploymentEvidence{}, errUATNotCurrent
}

func successfulEvidence(run domain.Run, evidence domain.DeploymentEvidence) *domain.DeploymentEvidence {
	for _, attempt := range run.Deployments {
		if attempt.Status == domain.DeploymentSucceeded && attempt.Evidence != nil && sameEvidence(*attempt.Evidence, evidence) {
			return attempt.Evidence
		}
	}
	return nil
}

func matchesEvidence(evidence *domain.DeploymentEvidence, env domain.Environment, sha, artifactID string) bool {
	return evidence != nil && sha != "" && artifactID != "" && evidence.Environment == env &&
		evidence.SHA == sha && evidence.ArtifactID == artifactID && evidence.Pipeline.ID != "" &&
		evidence.DeploymentID != "" && !evidence.DeployedAt.IsZero()
}

func sameEvidence(a, b domain.DeploymentEvidence) bool {
	return a.Environment == b.Environment && a.SHA == b.SHA && a.ArtifactID == b.ArtifactID &&
		a.Pipeline.ID == b.Pipeline.ID && a.DeploymentID == b.DeploymentID && a.DeployedAt.Equal(b.DeployedAt)
}
