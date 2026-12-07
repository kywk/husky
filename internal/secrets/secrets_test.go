package secrets

import (
	"errors"
	"testing"
)

func TestRefsDefaultDenyAndReservedNames(t *testing.T) {
	t.Setenv("ALLOWED_TOKEN", "value")
	t.Setenv("RUNNER_TOKEN", "runner-value")
	t.Setenv(AllowedRefsEnv, "")
	t.Setenv(RunnerRefsEnv, `{"instance/1":"env:RUNNER_TOKEN"}`)
	if _, err := Resolve("env:ALLOWED_TOKEN"); !errors.Is(err, ErrRefNotAllowed) {
		t.Fatalf("unset allowlist: %v", err)
	}
	t.Setenv(AllowedRefsEnv, " ALLOWED_TOKEN ,RUNNER_TOKEN,HUSKY_DATABASE_URL,HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY,HUSKY_DEV_ADMIN_TOKEN")
	if value, err := Resolve("env:ALLOWED_TOKEN"); err != nil || value != "value" {
		t.Fatalf("allowed ref: %q %v", value, err)
	}
	for _, name := range append([]string{"RUNNER_TOKEN", "OTHER_TOKEN"}, reservedNames...) {
		if err := CheckRef("env:" + name); !errors.Is(err, ErrRefNotAllowed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if value, err := ResolveRunnerRef("env:RUNNER_TOKEN"); err != nil || value != "runner-value" {
		t.Fatalf("runner ref: %q %v", value, err)
	}
	if _, err := ResolveRunnerRef("env:HUSKY_DATABASE_URL"); !errors.Is(err, ErrRefNotAllowed) {
		t.Fatalf("runner ref to reserved name: %v", err)
	}
	t.Setenv(RunnerRefsEnv, "not-json")
	if err := CheckRef("env:ALLOWED_TOKEN"); !errors.Is(err, ErrRefNotAllowed) {
		t.Fatalf("unreadable runner map: %v", err)
	}
}

func TestGitLabHosts(t *testing.T) {
	t.Setenv(AllowedHostsEnv, "")
	if err := CheckGitLabURL("https://gitlab.example"); !errors.Is(err, ErrHostNotAllowed) {
		t.Fatalf("unset allowlist: %v", err)
	}
	t.Setenv(AllowedHostsEnv, "GitLab.Example, internal.test:8443,[::1]:8080")
	for _, allowed := range []string{
		"https://gitlab.example/gitlab", "http://gitlab.example", "https://GITLAB.example.:443",
		"https://internal.test:8443", "http://[::1]:8080",
	} {
		if err := CheckGitLabURL(allowed); err != nil {
			t.Errorf("%s: %v", allowed, err)
		}
	}
	for _, denied := range []string{
		"https://gitlab.example:8443", "https://sub.gitlab.example", "https://gitlab.example.other",
		"https://internal.test", "https://user@gitlab.example", "ssh://gitlab.example", "gitlab.example",
	} {
		if err := CheckGitLabURL(denied); !errors.Is(err, ErrHostNotAllowed) {
			t.Errorf("%s: %v", denied, err)
		}
	}
}
