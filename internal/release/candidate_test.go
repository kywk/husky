package release

import (
	"errors"
	"testing"
	"time"

	"husky/internal/domain"
)

func TestApprovalRequiresConfirmedUAT(t *testing.T) {
	proof := domain.DeploymentEvidence{
		Environment: domain.EnvUAT, SHA: "candidate", ArtifactID: "immutable-image",
		Pipeline: domain.Pipeline{ID: "pipeline"}, DeploymentID: "deployment", DeployedAt: time.Now(),
	}
	run := domain.Run{ID: "run", ListID: "list", ReleaseKey: "r1", CandidateSHA: proof.SHA,
		Deployments: []domain.DeploymentAttempt{{Status: domain.DeploymentSucceeded, Evidence: &proof}}}
	current := domain.DeploymentVersion{RunID: run.ID, ListID: run.ListID, ReleaseKey: run.ReleaseKey, DeploymentEvidence: proof}
	confirmed := domain.EnvironmentStatus{State: domain.EnvironmentConfirmed, Current: &current}

	if got, err := currentEvidence(run, proof.ArtifactID, domain.EnvUAT, confirmed); err != nil || !sameEvidence(got, proof) {
		t.Fatalf("expected immutable deployment evidence, got %+v, %v", got, err)
	}

	for _, test := range []struct {
		name   string
		change func(*domain.EnvironmentStatus)
	}{
		{"another release deploying", func(env *domain.EnvironmentStatus) { env.State = domain.EnvironmentDeploying }},
		{"unverified UAT", func(env *domain.EnvironmentStatus) { env.State = domain.EnvironmentUnknown }},
		{"same SHA from another run", func(env *domain.EnvironmentStatus) { env.Current.RunID = "old" }},
		{"same candidate with different artifact", func(env *domain.EnvironmentStatus) { env.Current.ArtifactID = "another" }},
		{"unrecorded deployment", func(env *domain.EnvironmentStatus) { env.Current.DeploymentID = "another" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			env, version := confirmed, current
			env.Current = &version
			test.change(&env)
			if _, err := currentEvidence(run, proof.ArtifactID, domain.EnvUAT, env); !errors.Is(err, errUATNotCurrent) {
				t.Fatalf("expected uat_not_current, got %v", err)
			}
		})
	}
}

func TestReleaseMatchesOrderedSnapshot(t *testing.T) {
	list := domain.List{ID: "list", Kind: domain.ListRelease, ReleaseKey: "r1", Revision: 3,
		Cards: []domain.Card{
			{ID: "01", BranchRef: "refs/heads/ticket/A-2", TicketKey: "A-2", SHA: "first", BranchPresent: true},
			{ID: "02", BranchRef: "refs/heads/ticket/A-7", TicketKey: "A-7", SHA: "second", BranchPresent: true},
		}}
	run := domain.Run{ID: "run", BoardID: "board", ListID: list.ID, ReleaseKey: list.ReleaseKey,
		CandidateSHA: "candidate", Environment: domain.EnvUAT,
		Snapshot: domain.RunSnapshot{ListRevision: list.Revision, BaseSHA: "main", Cards: []domain.CardSnapshot{
			{CardID: "01", BranchRef: "refs/heads/ticket/A-2", TicketKey: "A-2", SHA: "first", BranchPresent: true},
			{CardID: "02", BranchRef: "refs/heads/ticket/A-7", TicketKey: "A-7", SHA: "second", BranchPresent: true},
		}}}
	if !matchesList("board", list, run) {
		t.Fatal("expected matching release snapshot")
	}
	if matchesList("another-board", list, run) {
		t.Fatal("accepted a run from another board")
	}
	for _, test := range []struct {
		name   string
		change func(*domain.List)
	}{
		{"reordered", func(list *domain.List) { list.Cards[0], list.Cards[1] = list.Cards[1], list.Cards[0] }},
		{"deleted branch", func(list *domain.List) { list.Cards[0].BranchPresent = false }},
		{"new commit", func(list *domain.List) { list.Cards[0].SHA = "new" }},
		{"old revision", func(list *domain.List) { list.Revision++ }},
	} {
		t.Run(test.name, func(t *testing.T) {
			changed := list
			changed.Cards = append([]domain.Card{}, list.Cards...)
			test.change(&changed)
			if matchesList(run.BoardID, changed, run) {
				t.Fatalf("accepted a changed release: %+v", changed)
			}
		})
	}
}

func TestConfiguredReleasePinsContentAndDestination(t *testing.T) {
	card := domain.Card{ID: "card", BranchRef: "refs/heads/ticket/REL-4", SHA: "approved", BranchPresent: true}
	list := releaseList{List: domain.List{ID: "batch", ReleaseKey: "r1", Kind: domain.ListRelease, Revision: 2, Cards: []domain.Card{card}},
		binding: &BatchBinding{LineID: "formal", StageID: "verify", ReleaseStageID: "ship", ConfigRevision: 3, TargetID: "a", VerificationEnvironment: "slot-a"}}
	snapshot := domain.RunSnapshot{ListRevision: 2, BaseSHA: "main", Cards: []domain.CardSnapshot{{
		CardID: card.ID, BranchRef: card.BranchRef, SHA: card.SHA, BranchPresent: true,
	}}}
	run := domain.Run{ID: "run", BoardID: "board", ListID: list.ID, ReleaseKey: list.ReleaseKey, Environment: "slot-a",
		CandidateSHA: "built", Snapshot: snapshot}
	if !matchesConfiguredList(run.BoardID, list, run) {
		t.Fatal("exact configured candidate did not match")
	}
	run.Snapshot.Upstream = &domain.UpstreamSnapshot{SHA: "outside-batch"}
	if matchesConfiguredList(run.BoardID, list, run) {
		t.Fatal("allowed a release candidate with inherited changes outside the batch")
	}
	frozenBinding := *list.binding
	j := job{candidate: candidate{Approval: Approval{Batch: &frozenBinding}, Snapshot: snapshot}}
	list.binding.ConfigRevision++
	if !j.matchesCurrentList(list) {
		t.Fatal("unrelated configuration revision invalidated pinned semantic scope")
	}
	list.binding.VerificationEnvironment = "slot-b"
	if j.matchesCurrentList(list) {
		t.Fatal("fast-forward accepted a changed verification target")
	}
}
