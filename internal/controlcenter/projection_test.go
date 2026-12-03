package controlcenter

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"husky/internal/domain"
)

func TestControlCenterMemberProof(t *testing.T) {
	card := domain.CardSnapshot{CardID: "101", BranchRef: "refs/heads/ticket/COM-101", TicketKey: "COM-101", SHA: "card-sha"}
	snapshot := fixtureSnapshot()
	snapshot.Cards = []domain.CardSnapshot{card}
	raw, _ := json.Marshal(snapshot)
	step := domain.MergeStep{Kind: domain.StepCard, Status: domain.StepMerged, CardID: card.CardID, InputSHA: card.SHA}
	candidate := candidateContents{runID: "candidate", sha: "candidate-sha", snapshot: raw, verified: true, steps: []domain.MergeStep{step}}
	if contents := collectMembers([]candidateContents{candidate}); !contents.complete || len(contents.branches) != 1 {
		t.Fatalf("valid card: %+v", contents)
	}
	mismatch := candidate
	mismatch.steps = []domain.MergeStep{{Kind: domain.StepCard, Status: domain.StepMerged, CardID: card.CardID, InputSHA: "other-sha"}}
	if contents := collectMembers([]candidateContents{mismatch}); contents.complete || len(contents.branches) != 0 {
		t.Fatalf("wrong SHA was included: %+v", contents)
	}
	legacy := candidateContents{snapshot: json.RawMessage(`{"baseSha":"base"}`), verified: true}
	if contents := collectMembers([]candidateContents{legacy}); contents.complete {
		t.Fatalf("missing cards should not be treated as a verified empty snapshot")
	}
	snapshot.Upstream = &domain.UpstreamSnapshot{RunID: candidate.runID, SHA: candidate.sha, DeploymentID: "deploy-old"}
	raw, _ = json.Marshal(snapshot)
	root := candidateContents{runID: "downstream", sha: "downstream-sha", snapshot: raw, verified: true,
		steps: []domain.MergeStep{{Kind: domain.StepUpstream, Status: domain.StepMerged, InputSHA: candidate.sha}, step}}
	if contents := collectMembers([]candidateContents{root, candidate}); !contents.complete || len(contents.branches) != 1 {
		t.Fatalf("deduplicated inherited card: %+v", contents)
	}
	if contents := collectMembers([]candidateContents{root}); contents.complete || len(contents.branches) != 1 {
		t.Fatalf("missing upstream should preserve the directly verified branch: %+v", contents)
	}
	root.steps[0].Status = domain.StepFailed
	if contents := collectMembers([]candidateContents{root, candidate}); contents.complete || len(contents.branches) != 1 {
		t.Fatalf("unmerged upstream: %+v", contents)
	}
}

func TestControlCenterParallelTargetsAndRoleConflict(t *testing.T) {
	board := boardTopology{
		Service: Service{BoardID: "board"},
		DEV:     "dev-slot", SIT: "dev-slot",
		DeploymentTopology: domain.DeploymentTopology{
			Lines: []domain.DeploymentLine{
				{ID: "default", Stages: []domain.DeploymentStage{{ID: "dev", Kind: "deploy", TargetID: "dev"}, {ID: "sit", Kind: "deploy", TargetID: "dev"}}},
				{ID: "canary", Stages: []domain.DeploymentStage{
					{ID: "base", Kind: "deploy", TargetID: "base"},
					{ID: "a", Kind: "deploy", TargetID: "a", UpstreamTargetID: "base"},
					{ID: "b", Kind: "deploy", TargetID: "b", UpstreamTargetID: "base"},
				}},
			},
			Targets: []domain.DeploymentTarget{
				{ID: "dev", Environment: "dev-slot"},
				{ID: "base", Environment: "staging"},
				{ID: "a", Environment: "Staging/a"},
				{ID: "b", Environment: "staging/a"},
			},
		},
	}
	columns := board.targetColumns()
	if columns["dev"].ID != "target:board:dev" || columns["a"].ID == columns["b"].ID {
		t.Fatalf("dynamic columns: %+v", columns)
	}
	var targets []*deploymentTarget
	for _, target := range board.Targets {
		targets = append(targets, &deploymentTarget{Target: Target{TargetID: target.ID}, Column: columns[target.ID],
			stages: board.targetStages(target.ID)})
	}
	branch := branchEvidence{current: targets[1:]}
	progress := branch.progress(board.promotions(targets))
	got := make([]string, 0, 2)
	for _, position := range progress.Positions {
		got = append(got, position.TargetID)
	}
	if !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("parallel targets: %+v", progress)
	}
}

func TestControlCenterCursorScope(t *testing.T) {
	snapshot := savedSnapshot{id: "snapshot-1", signingKey: "fixture key"}
	resource := cellScope("board", "env:staging/canary", "canary")
	cursor := snapshot.cursor(resource, "COM-248", 5)
	if after, err := snapshot.cursorAfter(resource, cursor, 5); err != nil || after != "COM-248" {
		t.Fatalf("cursor roundtrip: %q %v", after, err)
	}
	for _, test := range []struct {
		snapshot      savedSnapshot
		scope, cursor string
		limit         int
	}{
		{snapshot, resource, cursor, 4},
		{snapshot, cellScope("board", "env:staging/canary", ""), cursor, 5},
		{snapshot, ticketIndex, cursor, 5},
		{savedSnapshot{id: "snapshot-2", signingKey: snapshot.signingKey}, resource, cursor, 5},
		{snapshot, resource, cursor + "aa", 5},
	} {
		if _, err := test.snapshot.cursorAfter(test.scope, test.cursor, test.limit); !errors.Is(err, invalidCursor) {
			t.Errorf("wrong scope accepted: %+v (%v)", test, err)
		}
	}
	var claims cursorClaims
	body, signature, ok := unseal(cursor, &claims)
	if !ok || len(signature) == 0 || len(body) == 0 || !reflect.DeepEqual(claims, cursorClaims{Last: "COM-248", Limit: 5}) {
		t.Fatal("invalid fixture cursor")
	}
}
