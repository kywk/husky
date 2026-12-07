package main

import (
	"errors"
	"strings"
	"testing"

	"husky/internal/store"
)

func TestReportListsNamesAndHostsWithoutValues(t *testing.T) {
	t.Setenv("LISTED_TOKEN", "listed-secret-value")
	t.Setenv("MISSING_HOOK", "missing-secret-value")
	t.Setenv("HUSKY_DEV_ADMIN_TOKEN", "admin-secret-value")
	t.Setenv("HUSKY_RUNNER_TOKEN_REFS", "")
	t.Setenv("HUSKY_ALLOWED_SECRET_REFS", "LISTED_TOKEN")
	t.Setenv("HUSKY_GITLAB_ALLOWED_HOSTS", "gitlab.example")
	references := []store.ConnectionReference{
		{BaseURL: "https://gitlab.example", CredentialRef: "env:LISTED_TOKEN", WebhookSecretRef: "env:MISSING_HOOK"},
		{BaseURL: "https://other.example:8443/gitlab", CredentialRef: "env:HUSKY_DEV_ADMIN_TOKEN"},
	}
	var output strings.Builder
	if err := report(references, &output); !errors.Is(err, errIncomplete) {
		t.Fatalf("report error = %v", err)
	}
	for _, line := range []string{
		"已列入\tLISTED_TOKEN", "缺漏\tMISSING_HOOK", "保留名稱\tHUSKY_DEV_ADMIN_TOKEN",
		"已列入\tgitlab.example", "缺漏\tother.example:8443",
	} {
		if !strings.Contains(output.String(), line) {
			t.Errorf("missing %q in:\n%s", line, output.String())
		}
	}
	if strings.Contains(output.String(), "secret-value") {
		t.Fatal("report printed a secret value")
	}
	output.Reset()
	if err := report(references[:0], &output); err != nil {
		t.Fatalf("empty database: %v", err)
	}
}
