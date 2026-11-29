package release

import (
	"context"

	"husky/internal/domain"
)

// legacyCandidates lists UAT artifacts for the active revision of one legacy
// release. The approve and publish commands still validate candidate evidence.
func (s *Store) legacyCandidates(ctx context.Context, boardID, listID string) (legacyCandidateView, error) {
	view := legacyCandidateView{BoardID: boardID, ReleaseListID: listID}
	err := s.db.Pool().QueryRow(ctx, `
		SELECT l.revision, COALESCE(items.candidates, '[]'::jsonb)
		FROM board_lists l
		LEFT JOIN LATERAL (
			SELECT jsonb_agg(jsonb_build_object('runId', r.id, 'sha', r.candidate_sha, 'artifactId', attempt.artifact_id)
			                 ORDER BY r.created_at DESC, r.id DESC) AS candidates
			FROM orchestration_runs r
			JOIN LATERAL (
				SELECT d.evidence->>'artifactId' AS artifact_id
				FROM orchestration_dispatches request JOIN orchestration_deployments d USING (operation_id)
				WHERE request.run_id = r.id AND NOT request.publication AND d.status = 'succeeded'
				  AND d.evidence->>'environment' = 'UAT' AND d.evidence->>'sha' = r.candidate_sha
				ORDER BY d.attempt_order DESC LIMIT 1
			) attempt ON attempt.artifact_id <> ''
			WHERE (r.board_id, r.list_id) = (l.board_id, l.id)
			  AND r.line_id IS NULL AND r.environment = 'UAT' AND r.snapshot->>'listRevision' = l.revision::text
		) items ON true
		WHERE l.board_id = $1 AND l.id = $2 AND l.kind = 'release' AND l.archived_at IS NULL
		  AND EXISTS (SELECT 1 FROM orchestration_legacy_bindings legacy
		              WHERE (legacy.board_id, legacy.list_id) = (l.board_id, l.id))
	`, boardID, listID).Scan(&view.ListRevision, &view.Candidates)
	return view, mapNotFound(err)
}

type legacyCandidateView struct {
	BoardID       string             `json:"boardId"`
	ReleaseListID string             `json:"releaseListId"`
	ListRevision  domain.Revision    `json:"listRevision"`
	Candidates    []releaseCandidate `json:"candidates"`
}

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
