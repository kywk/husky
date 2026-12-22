package branchref

import (
	"regexp"
	"strings"
	"testing"
)

func TestTicketKey(t *testing.T) {
	for _, tc := range []struct{ pattern, ref, want string }{
		{"^task/([A-Z]+-[0-9]+)-(.*)$", Heads + "task/TW-42-web", "TW-42"},
		{"^task/([A-Z]+-[0-9]+)-(.*)$", "task/TW-42-api", "TW-42"},
		{"[A-Z]+-[0-9]+", Heads + "task/TW-42", "TW-42"},
		{"^task/(.*)", "refs/tags/task/TW-42", ""},
		{"^task/(.*)", Heads + Heads + "task/TW-42", ""},
		{"^(optional)?(main)$", Heads + "main", ""},
	} {
		if got := TicketKey(regexp.MustCompile(tc.pattern), tc.ref); got != tc.want {
			t.Errorf("%q on %s: got %q want %q", tc.pattern, tc.ref, got, tc.want)
		}
	}
}

func TestBranchNamespaces(t *testing.T) {
	for _, name := range []string{"preview", "husky", "husky/test", "preview/v1"} {
		if !IsManagedBranch(Heads+name) || IsManagedBranch(name) || ValidateBaseBranch(name) == nil {
			t.Errorf("reserved %q", name)
		}
	}
	for _, name := range []string{"", "HEAD", "@", "-opt", "a..b", "a.lock/b", "a/.b", "a//b", "a\nb", "refs/heads/main", "a@{1}", "v."} {
		if ValidateBaseBranch(name) == nil {
			t.Errorf("accepted %q", name)
		}
	}
	for _, name := range []string{"husky2", "previews/task", "main"} {
		if IsManagedBranch(Heads+name) || ValidateBaseBranch(name) != nil {
			t.Errorf("rejected %q", name)
		}
	}
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"a", "a", true}, {"a", "a/b/c", true}, {"a", "ab", false}, {"a/b", "a/bc", false}, {"a/b", "a/c", false},
	} {
		if Overlap(tc.a, tc.b) != tc.want || Overlap(tc.b, tc.a) != tc.want {
			t.Errorf("overlap %v", tc)
		}
	}
}

func TestSuccessBranch(t *testing.T) {
	for _, tc := range []struct{ name, pattern, reason string }{
		{"refs/tags/x", "", "reserved"}, {"preview/x", "", "reserved"}, {"main/v1", "", "protected"}, {"stable", "", "protected"},
		{"release/task", "", ""}, {"work", "work/*", "overlaps ticket"}, {"work/x/y", "work/*", "overlaps ticket"},
		{"work/x", "work/*", "overlaps ticket"}, {"work", "work[/]x", "overlaps ticket"}, {"works", "work/*", ""},
		{"ok", "[", "invalid ticket"}, {"bad name", "", "short Git"}, {strings.Repeat("a", 1024), "", ""}, {strings.Repeat("a", 1025), "", "short Git"},
	} {
		err := ValidateSuccessBranch(tc.name, "stable/base", "", tc.pattern)
		if (err == nil) != (tc.reason == "") || err != nil && !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%q %q: %v, want %q", tc.name, tc.pattern, err, tc.reason)
		}
	}
	if !MatchesTicketBranch("ticket/42", []string{"[", "ticket/*"}) || MatchesTicketBranch("ticket/42/ui", []string{"ticket/*"}) {
		t.Fatal("glob must match one path component")
	}
}
