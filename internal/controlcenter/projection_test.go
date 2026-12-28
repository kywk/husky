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
	rekeyed := candidate
	rekeyed.activeKeys = map[string]string{card.CardID: "TW-5"}
	if got := collectMembers([]candidateContents{rekeyed}); len(got.branches) != 1 || got.branches[0].ticketKey != "TW-5" {
		t.Fatalf("reextracted key: %+v", got)
	}
	rekeyed.activeKeys[card.CardID] = ""
	if got := collectMembers([]candidateContents{rekeyed}); len(got.branches) != 0 {
		t.Fatalf("unmatched key: %+v", got)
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

	direct := domain.CardSnapshot{CardID: "102", BranchRef: "refs/heads/ticket/COM-099", TicketKey: "COM-099", SHA: "direct-sha"}
	snapshot.Cards = []domain.CardSnapshot{direct, card}
	root.snapshot, _ = json.Marshal(snapshot)
	root.steps[0].Status = domain.StepMerged
	root.steps = append(root.steps, domain.MergeStep{Kind: domain.StepCard, Status: domain.StepMerged,
		CardID: direct.CardID, InputSHA: direct.SHA})
	if contents := collectMembers([]candidateContents{root, candidate}); !contents.complete ||
		len(contents.branches) != 2 || contents.branches[0].ticketKey != "COM-101" || contents.branches[1].ticketKey != "COM-099" {
		t.Fatalf("upstream first, then direct members: %+v", contents)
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
	cursor := snapshot.cursor(resource, 5, 5)
	if after, err := snapshot.cursorAfter(resource, cursor, 5); err != nil || after != 5 {
		t.Fatalf("cursor roundtrip: %d %v", after, err)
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
	if !ok || len(signature) == 0 || len(body) == 0 || !reflect.DeepEqual(claims, cursorClaims{Last: 5, Limit: 5}) {
		t.Fatal("invalid fixture cursor")
	}
}

func TestControlCenterOverviewCoverage(t *testing.T) {
	board := boardTopology{Service: Service{BoardID: "board", Name: "CMS"}}
	production := roleColumn("PROD")
	a := &deploymentTarget{
		Target: Target{TargetID: "prod-a", State: domain.EnvironmentConfirmed, Current: &Version{OperationID: "a"}},
		Column: production, members: versionMembers{complete: true},
	}
	b := &deploymentTarget{Target: Target{TargetID: "prod-b", State: domain.EnvironmentUnknown}, Column: production}
	for _, key := range []string{"COM-248", "COM-247", "COM-246", "COM-245", "COM-244", "COM-243"} {
		a.members.branches = append(a.members.branches, branchIdentity{"card-" + key, key, "refs/heads/ticket/" + key})
	}
	a.members.branches = append(a.members.branches, branchIdentity{"card-2", "COM-248", "refs/heads/ticket/COM-248-ui"})
	m := matrix{
		boards: []boardTopology{board}, columns: []Column{{ID: "local", Kind: "local"}, production},
		targets: map[string][]*deploymentTarget{board.BoardID: {a, b}},
	}
	rows, snapshot := m.overviewRows(nil)
	cell := rows[0].Cells[1]
	want := []string{"COM-248", "COM-247", "COM-246", "COM-245", "COM-244"}
	if cell.Coverage != "partial" || cell.TotalTickets != nil || !slices.Equal(refKeys(cell.Preview), want) {
		t.Fatalf("partial union: %+v", cell)
	}
	unionScope := cellScope("board", "role:PROD", "")
	slotScope := cellScope("board", "role:PROD", "prod-a")
	for _, scope := range snapshot.scopes {
		if (scope.Scope == unionScope && scope.Total != nil) ||
			(scope.Scope == slotScope && (scope.Total == nil || *scope.Total != 6)) {
			t.Fatalf("wrong snapshot scope total: %+v", scope)
		}
	}
	b.State = domain.EnvironmentEmpty
	rows, _ = m.overviewRows(nil)
	cell = rows[0].Cells[1]
	if cell.Coverage != "complete" || cell.TotalTickets == nil || *cell.TotalTickets != 6 || !slices.Equal(refKeys(cell.Preview), want) {
		t.Fatalf("exact union: %+v", cell)
	}
}

// 版本內容無法完整證實時，活動分支可能已在該環境，不能顯示成 LOCAL。
func TestControlCenterUnresolvedMembership(t *testing.T) {
	active := branchRecord{branchIdentity: branchIdentity{"101", "COM-101", "refs/heads/ticket/COM-101"}, active: true}
	version := &Version{OperationID: "op"}
	for name, test := range map[string]struct {
		target deploymentTarget
		want   string
	}{
		"empty target":                {deploymentTarget{Target: Target{State: domain.EnvironmentEmpty}}, "local"},
		"complete current":            {deploymentTarget{Target: Target{Current: version}, members: versionMembers{complete: true}}, "local"},
		"incomplete current":          {deploymentTarget{Target: Target{Current: version}}, "unknown"},
		"complete last successful":    {deploymentTarget{Target: Target{State: domain.EnvironmentUnknown, LastSuccessful: version}, last: versionMembers{complete: true}}, "local"},
		"incomplete last successful":  {deploymentTarget{Target: Target{State: domain.EnvironmentUnknown, LastSuccessful: version}}, "unknown"},
		"unattributed external state": {deploymentTarget{Target: Target{State: domain.EnvironmentUnknown}, unattributed: true}, "unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			branches := branchesByEvidence([]branchRecord{active}, []*deploymentTarget{&test.target})
			if got := branches[active.branchIdentity].state(); got != test.want {
				t.Fatalf("got %s, want %s", got, test.want)
			}
		})
	}
}
