package templates

import (
	"errors"
	"testing"

	"husky/internal/lines"
	"husky/internal/store"
)

func TestDraftValidatesRepositoryBranchesAndTopologyTogether(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Draft)
	}{
		{"full base ref", func(d *Draft) { d.BaseBranch = "refs/heads/main" }},
		{"husky base branch", func(d *Draft) { d.BaseBranch = "husky/dev" }},
		{"preview base branch", func(d *Draft) { d.BaseBranch = "preview/lines/run" }},
		{"ticket glob", func(d *Draft) { d.TicketBranchPatterns = []string{"work/*", "change/["} }},
		{"empty ticket globs", func(d *Draft) { d.TicketBranchPatterns = []string{} }},
		{"success branch overlaps base", func(d *Draft) { d.BaseBranch = "deploy/staging" }},
		{"success branch overlaps ticket", func(d *Draft) { d.TicketBranchPatterns = []string{"work/*", "deploy/*"} }},
		{"missing target", func(d *Draft) { d.Targets = []lines.Target{} }},
		{"cyclic upstream", func(d *Draft) { d.Lines[0].Stages[0].UpstreamTargetID = "qa" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := sampleDraft(" Internal ", "integration", "qa", "staging", "deploy/staging")
			if err := draft.validate(); err != nil || draft.Name != "Internal" {
				t.Fatalf("valid draft returned %q, %v", draft.Name, err)
			}
			tc.edit(&draft)
			if err := draft.validate(); !errors.Is(err, store.ErrInvalid) {
				t.Fatalf("invalid draft returned %v", err)
			}
		})
	}
}
