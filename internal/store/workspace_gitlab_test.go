package store

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"husky/internal/secrets"
)

func TestWorkspaceGitLabTransaction(t *testing.T) {
	ctx := t.Context()
	db := openPostgresSchema(t)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Setenv(secrets.AllowedHostsEnv, "git.example,other.example")
	t.Setenv(secrets.AllowedRefsEnv, "RF_TEST_REF")
	t.Setenv(secrets.RunnerRefsEnv, "")
	t.Setenv(gitLabTokenKeyEnv, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	create := func(name string) string {
		w, err := db.CreateWorkspace(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return w.ID
	}
	a, b := create("Alpha"), create("Beta")
	t.Setenv("RF_TEST_REF", b)
	in := WorkspaceGitLabInput{BaseURL: " https://GIT.example:443/ ", Authentication: "none", IncludeSubgroups: true}
	save := func(id string, input WorkspaceGitLabInput, want string) WorkspaceGitLab {
		t.Helper()
		got, err := db.SaveWorkspaceGitLab(ctx, id, input)
		if err != nil {
			t.Fatal(err)
		}
		value, err := got.ResolveToken()
		if err != nil || value != want || got.Authentication() != input.Authentication || got.Revision != input.ExpectedRevision+1 || got.WorkspaceID != id {
			t.Fatal("unexpected credential, revision or workspace")
		}
		return got
	}
	other := save(b, in, "")
	first := save(a, in, "")
	if first.BaseURL != "https://git.example" || first.IncludeSubgroups || first.ID == other.ID {
		t.Fatal("normalization or isolation failed")
	}
	in.ExpectedRevision = first.Revision
	in.Authentication = "environment"
	in.CredentialRef = "env:RF_TEST_REF"
	env := save(a, in, b)
	in.ExpectedRevision = env.Revision
	in.Authentication = "token"
	in.CredentialRef = ""
	in.AccessToken = a
	in.GroupIdentifier = " team/sub "
	skip := true
	in.SkipTLSVerify = &skip
	direct := save(a, in, a)
	if direct.GroupIdentifier != "team/sub" || !direct.IncludeSubgroups || !direct.SkipTLSVerify || bytes.Contains(direct.accessTokenCiphertext, []byte(a)) {
		t.Fatal("unexpected direct settings")
	}
	in.AccessToken = ""
	in.SkipTLSVerify = nil
	in.ExpectedRevision = direct.Revision
	kept := save(a, in, a)
	if !bytes.Equal(kept.accessTokenCiphertext, direct.accessTokenCiphertext) || !kept.SkipTLSVerify {
		t.Fatal("same site settings lost")
	}
	in.ExpectedRevision = kept.Revision
	unchanged := func() {
		t.Helper()
		for _, want := range []WorkspaceGitLab{kept, other} {
			got, err := db.WorkspaceGitLab(ctx, want.WorkspaceID)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatal("persisted settings changed after rejection")
			}
		}
	}
	for _, tc := range []struct {
		change func(*WorkspaceGitLabInput)
		want   error
	}{
		{func(x *WorkspaceGitLabInput) { x.ExpectedRevision--; x.BaseURL = "https://other.example" }, ErrWorkspaceGitLabChanged},
		{func(x *WorkspaceGitLabInput) { x.BaseURL = "https://other.example" }, ErrInvalid},
		{func(x *WorkspaceGitLabInput) { x.BaseURL = "https://blocked.example" }, secrets.ErrHostNotAllowed},
		{func(x *WorkspaceGitLabInput) { x.BaseURL = "bad" }, ErrInvalid},
		{func(x *WorkspaceGitLabInput) { x.BaseURL = "http://git.example"; x.SkipTLSVerify = &skip }, ErrInvalid},
		{func(x *WorkspaceGitLabInput) { x.GroupIdentifier = "a//b" }, ErrInvalid},
		{func(x *WorkspaceGitLabInput) { x.GroupIdentifier = "a/.." }, ErrInvalid},
		{func(x *WorkspaceGitLabInput) { x.WebhookSecretRef = "bad" }, ErrInvalid},
		{func(x *WorkspaceGitLabInput) { x.WebhookSecretRef = "env:DENIED" }, secrets.ErrRefNotAllowed},
		{func(x *WorkspaceGitLabInput) { x.Authentication = "none"; x.AccessToken = a }, ErrInvalid},
		{func(x *WorkspaceGitLabInput) { x.Authentication = "environment" }, ErrInvalid},
		{func(x *WorkspaceGitLabInput) { x.Authentication = "environment"; x.CredentialRef = "env:DENIED" }, secrets.ErrRefNotAllowed},
		{func(x *WorkspaceGitLabInput) { x.AccessToken = " " }, ErrInvalid},
		{func(x *WorkspaceGitLabInput) { x.Authentication = "unknown" }, ErrInvalid},
	} {
		x := in
		tc.change(&x)
		if _, err := db.SaveWorkspaceGitLab(ctx, a, x); !errors.Is(err, tc.want) {
			t.Fatalf("got %v, want %v", err, tc.want)
		}
		unchanged()
	}
	// Fail after the connection's ciphertext has already been replaced.
	if _, err := db.pool.Exec(ctx, `ALTER TABLE workspace_gitlab_settings ADD CONSTRAINT reject_group CHECK (group_identifier <> 'reject')`); err != nil {
		t.Fatal(err)
	}
	failed := in
	failed.AccessToken = b
	failed.GroupIdentifier = "reject"
	_, err := db.SaveWorkspaceGitLab(ctx, a, failed)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "reject_group" {
		t.Fatalf("unexpected injection result: %v", err)
	}
	unchanged()

	// Reject the final audit insert after the revision has been incremented.
	if _, err := db.pool.Exec(ctx, `ALTER TABLE governance_events ADD CONSTRAINT reject_actor CHECK (actor_id <> 'reject')`); err != nil {
		t.Fatal(err)
	}
	failed.GroupIdentifier = "changed"
	failed.ActorID = "reject"
	_, err = db.SaveWorkspaceGitLab(ctx, a, failed)
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "reject_actor" {
		t.Fatalf("unexpected audit failure: %v", err)
	}
	unchanged()
	t.Run("missing key", func(t *testing.T) {
		t.Setenv(gitLabTokenKeyEnv, "")
		if _, err := db.SaveWorkspaceGitLab(ctx, a, failed); !errors.Is(err, ErrGitLabTokenKey) {
			t.Fatalf("unexpected key error: %v", err)
		}
	})
	unchanged()

	// Hold the workspace row while a competing save attempts to enter.
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT id FROM workspaces WHERE id=$1 FOR NO KEY UPDATE", a); err != nil {
		t.Fatal(err)
	}
	limited, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, err := db.SaveWorkspaceGitLab(limited, a, in); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected lock timeout: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	unchanged()
	in.BaseURL = "https://other.example"
	in.AccessToken = b
	in.ActorID = "operator"
	moved := save(a, in, b)
	if moved.ID == kept.ID || moved.SkipTLSVerify {
		t.Fatal("site-specific settings reused")
	}
}

func TestWorkspaceGitLabProjectScope(t *testing.T) {
	ctx := t.Context()
	db := openPostgresSchema(t)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Setenv(secrets.AllowedHostsEnv, "git.example")
	t.Setenv(secrets.AllowedRefsEnv, "RF_PROJECT_REF")
	t.Setenv(secrets.RunnerRefsEnv, "")
	create := func(name string) WorkspaceGitLab {
		t.Helper()
		ws, err := db.CreateWorkspace(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := db.SaveWorkspaceGitLab(ctx, ws.ID, WorkspaceGitLabInput{BaseURL: "https://git.example", Authentication: "none"})
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	a, b := create("A"), create("B")
	link := GitLabBinding{BaseURL: a.BaseURL, WorkspaceConnectionID: a.ID, WorkspaceConnectionRevision: a.Revision, ProjectID: "17"}
	if _, err := db.CreateBoard(ctx, b.WorkspaceID, "Other", link, SettingsPatch{}); !errors.Is(err, ErrWorkspaceGitLabChanged) {
		t.Fatalf("cross-workspace connection: %v", err)
	}
	board, err := db.CreateBoard(ctx, a.WorkspaceID, "Orders", link, SettingsPatch{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cfg  WorkspaceGitLab
		want string
	}{{a, board.ID}, {b, ""}} {
		registered, err := db.RegisteredGitLabProjects(ctx, tc.cfg, []string{"17", "18"})
		if err != nil || !reflect.DeepEqual(registered, map[string]string{"17": tc.want}) {
			t.Fatalf("registration %+v: %v", registered, err)
		}
	}
	t.Setenv("RF_PROJECT_REF", a.WorkspaceID)
	skip := true
	_, err = db.SaveWorkspaceGitLab(ctx, a.WorkspaceID, WorkspaceGitLabInput{BaseURL: a.BaseURL, ExpectedRevision: a.Revision, Authentication: "environment", CredentialRef: "env:RF_PROJECT_REF", SkipTLSVerify: &skip})
	if err != nil {
		t.Fatal(err)
	}
	access, err := db.ResolveGitLabAccess(ctx, a.Connection)
	if err != nil || access.Token != a.WorkspaceID || !access.SkipTLSVerify {
		t.Fatal("cached connection did not read both current settings")
	}
	a.Connection.WorkspaceID = b.WorkspaceID
	if got, err := db.ResolveGitLabAccess(ctx, a.Connection); !errors.Is(err, ErrNotFound) || got != (GitLabAccess{}) {
		t.Fatal("cross-workspace access")
	}
}
