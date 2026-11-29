package lines

import (
	"errors"
	"testing"

	"husky/internal/store"
)

func TestSuccessBranchValidation(t *testing.T) {
	for _, tc := range []struct {
		name, branch, second string
		formal, wantError    bool
	}{
		{name: "default"},
		{name: "different leaves", branch: "deploy/staging", second: "deploy/qa"},
		{name: "same ref", branch: "deploy/staging", second: "deploy/staging", wantError: true},
		{name: "namespace", branch: "deploy/staging", second: "deploy", wantError: true},
		{name: "short ref", branch: "refs/heads/deploy/staging", wantError: true},
		{name: "preview namespace root", branch: "preview", wantError: true},
		{name: "internal namespace", branch: "husky/targets/staging", wantError: true},
		{name: "main namespace", branch: "main/uat", wantError: true},
		{name: "base ancestor", branch: "release", wantError: true},
		{name: "base descendant", branch: "release/main/uat", wantError: true},
		{name: "ticket ref", branch: "work/PAY-1", wantError: true},
		{name: "ticket namespace root", branch: "work", wantError: true},
		{name: "ticket ancestor", branch: "work/PAY-1/detail", wantError: true},
		{name: "illegal ref", branch: "bad/.lock", wantError: true},
		{name: "formal release target", branch: "deploy/prod", formal: true, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			topology := Topology{
				Targets: []Target{{ID: "qa", SuccessBranch: tc.branch}, {ID: "staging", SuccessBranch: tc.second}},
			}
			if tc.formal {
				topology.Lines = []Line{{Stages: []Stage{{Kind: release, TargetID: "qa"}}}}
			}
			err := ValidateSuccessBranches(topology, "release/main", "work/PAY-*")
			if tc.wantError && !errors.Is(err, store.ErrInvalid) || !tc.wantError && err != nil {
				t.Fatalf("ValidateSuccessBranches returned %v", err)
			}
		})
	}
}

func TestSuccessBranchProtectsTicketGlobDirectories(t *testing.T) {
	topology := Topology{Targets: []Target{{ID: "qa", SuccessBranch: "work"}}}
	for _, glob := range []string{`work/PAY-*`, `work\/PAY-*`, `work[/]PAY-*`, `work[.-0]PAY-*`} {
		if err := ValidateSuccessBranches(topology, "main", glob); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("success branch can occupy a directory used by ticket glob %q: %v", glob, err)
		}
	}
}
