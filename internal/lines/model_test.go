package lines

import (
	"errors"
	"maps"
	"testing"

	"husky/internal/store"
)

func TestStageUsageProtectsActiveBatchesAndAssignments(t *testing.T) {
	legacyVerification := Destination{LineID: "default", StageID: "uat"}
	legacyRelease := Destination{LineID: "default", StageID: "release"}
	configuredVerification := Destination{LineID: "internal", StageID: "qa"}
	configuredRelease := Destination{LineID: "internal", StageID: "publish"}
	assigned := Destination{LineID: "internal", StageID: "tracking"}
	empty := Destination{LineID: "internal", StageID: "spare"}
	previous := map[Destination]Stage{
		legacyVerification: {Kind: deploy}, legacyRelease: {Kind: release},
		configuredVerification: {Kind: deploy}, configuredRelease: {Kind: release},
		assigned: {Kind: tracking}, empty: {Kind: deploy, TargetID: "sit"},
	}
	view := View{
		Assignments: []Assignment{{Destination: assigned}},
		ReleaseBatches: []ReleaseBatch{
			{LineID: "default", StageID: "uat", ReleaseStageID: "release"},
			{LineID: "internal", StageID: "qa", ReleaseStageID: "publish"},
		},
	}
	for _, stage := range []Destination{assigned, legacyVerification, legacyRelease, configuredVerification, configuredRelease, empty} {
		t.Run(stage.LineID+"/"+stage.StageID, func(t *testing.T) {
			next := maps.Clone(previous)
			delete(next, stage)
			err := validateStageUsage(view, previous, next)
			if stage != empty && !errors.Is(err, errStageInUse) || stage == empty && err != nil {
				t.Fatalf("remove %v returned %v", stage, err)
			}
		})
	}
	old := maps.Clone(previous)
	delete(old, legacyRelease)
	if err := validateStageUsage(view, old, old); err != nil {
		t.Fatalf("existing orphaned default batch blocked an unrelated update: %v", err)
	}
	if err := validateStageUsage(view, old, previous); err != nil {
		t.Fatalf("restoring the original stage returned %v", err)
	}
}

func TestTopologyValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Topology)
	}{
		{name: "valid shared target"},
		{name: "duplicate stage", change: func(topology *Topology) {
			topology.Lines[0].Stages = append(topology.Lines[0].Stages, topology.Lines[0].Stages[0])
		}},
		{name: "line without stages", change: func(topology *Topology) {
			topology.Lines[1].Stages = nil
		}},
		{name: "duplicate physical target", change: func(topology *Topology) {
			topology.Targets[1].Environment = topology.Targets[0].Environment
		}},
		{name: "missing upstream target", change: func(topology *Topology) {
			topology.Lines[0].Stages[0].UpstreamTargetID = "missing"
		}},
		{name: "cycle across lines", change: func(topology *Topology) {
			topology.Lines[1].Stages[0].UpstreamTargetID = "dev"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			topology := Topology{
				Lines: []Line{
					{ID: "default", Name: "Default", Stages: []Stage{
						{ID: "dev", Name: "DEV", Kind: deploy, TargetID: "dev", UpstreamTargetID: "uat"},
						{ID: "uat", Name: "UAT", Kind: deploy, TargetID: "uat"},
					}},
					{ID: "internal", Name: "Internal", Stages: []Stage{{ID: "qa", Name: "QA", Kind: deploy, TargetID: "uat"}}},
				},
				Targets: []Target{{ID: "dev", Name: "DEV", Environment: "dev/shared"}, {ID: "uat", Name: "UAT", Environment: "uat"}},
			}
			if tc.change != nil {
				tc.change(&topology)
			}
			err := validateTopology(topology)
			if tc.change == nil && err != nil || tc.change != nil && !errors.Is(err, store.ErrInvalid) {
				t.Fatalf("validateTopology returned %v", err)
			}
		})
	}
}

func TestAssignmentPlanMovesOnlySelectedLocation(t *testing.T) {
	dev := Destination{LineID: "default", StageID: "dev"}
	qa := Destination{LineID: "internal", StageID: "qa"}
	view := View{
		Topology: Topology{Lines: []Line{
			{ID: "default", Stages: []Stage{{ID: "dev", Kind: deploy}}},
			{ID: "internal", Stages: []Stage{{ID: "qa", Kind: deploy}}},
		}},
		Assignments: []Assignment{
			{ID: "legacy", CardID: "card", Destination: dev},
			{ID: "other", CardID: "other-card", Destination: qa},
			{ID: "selected", CardID: "card", Destination: qa, Position: 1},
		},
	}
	plan, err := planAssignments(assignmentRequest{
		Operation: "move", CardID: "card", AssignmentID: "selected",
		Destinations: []requestedDestination{{Destination: qa, BeforeAssignmentID: "other"}},
	}, view)
	if err != nil || len(plan.orders) != 1 || plan.orders[qa][0].ID != "selected" {
		t.Fatalf("unexpected reorder: %+v, %v", plan.orders, err)
	}
	plan, err = planAssignments(assignmentRequest{
		Operation: "move", CardID: "card", AssignmentID: "selected",
		Destinations: []requestedDestination{{Destination: dev}},
	}, view)
	if err != nil || len(plan.orders) != 1 || len(plan.orders[qa]) != 1 || plan.orders[qa][0].ID != "other" {
		t.Fatalf("unexpected move into an existing assignment: %+v, %v", plan.orders, err)
	}
}
