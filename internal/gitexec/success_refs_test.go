package gitexec_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"husky/internal/domain"
	"husky/internal/gitexec"
	"husky/internal/provider"
)

func TestCustomSuccessRefCASWithRealGit(t *testing.T) {
	t.Run("isolated", func(t *testing.T) { testCustomSuccessRefCAS(t, false) })
	t.Run("cached", func(t *testing.T) { testCustomSuccessRefCAS(t, true) })
}

func testCustomSuccessRefCAS(t *testing.T, cached bool) {
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root := t.TempDir()
	remote, seed := filepath.Join(root, "remote.git"), filepath.Join(root, "seed")
	git(t, root, "init", "--bare", "--initial-branch=main", remote)
	git(t, root, "init", "--initial-branch=main", seed)
	git(t, seed, "config", "user.name", "Husky test")
	git(t, seed, "config", "user.email", "test@localhost")
	base := commit(t, seed, map[string]string{"base.txt": "base"})
	git(t, seed, "switch", "-c", "ticket/PAY-1")
	candidate := commit(t, seed, map[string]string{"ticket.txt": "candidate"})
	other := commit(t, seed, map[string]string{"other.txt": "external change"})
	git(t, seed, "branch", "release/base", base)
	git(t, seed, "branch", "deploy/staging", base)
	git(t, seed, "branch", "occupied/child", base)
	git(t, seed, "push", remote, "--all")

	const ref = "refs/heads/deploy/staging"
	const repoURL = "project-42"
	var authorized provider.RefUpdate
	checks := 0
	executor := gitexec.New(func(_ context.Context, _ domain.RepositoryID) (gitexec.Repository, error) {
		return gitexec.Repository{
			Remote: remote, BaseRef: "refs/heads/release/base", TicketBranchPatterns: []string{"ticket/*"},
			AuthorizeSuccessRef: func(_ context.Context, update provider.RefUpdate) error {
				checks++
				if update != authorized {
					return errors.New("no deployment recorded for this ref and SHA")
				}
				return nil
			},
		}, nil
	})
	if cached {
		useCache(t, executor, filepath.Join(root, "cache"))
	}
	repo := domain.RepositoryID{ProjectID: repoURL}
	cas := func(update provider.RefUpdate) error { return executor.CompareAndSwapRef(t.Context(), repo, update) }
	update := provider.RefUpdate{Ref: ref, ExpectedSHA: base, NewSHA: candidate, SuccessRunID: "run-1"}
	if err := cas(update); err == nil {
		t.Fatal("ref was writable before the deployment was recorded")
	}
	authorized = update
	withoutRun := update
	withoutRun.SuccessRunID = ""
	if err := cas(withoutRun); err == nil {
		t.Fatal("custom ref was writable without a run")
	}
	for _, name := range []string{"deploy/other", "deploy/staging/other"} {
		wrongRef := update
		wrongRef.Ref = "refs/heads/" + name
		if err := cas(wrongRef); err == nil {
			t.Fatalf("run wrote an unpinned ref %q", wrongRef.Ref)
		}
	}
	wrongSHA := update
	wrongSHA.NewSHA = other
	if err := cas(wrongSHA); err == nil {
		t.Fatal("run wrote a SHA different from the deployed one")
	}
	for _, name := range []string{"main", "release", "release/base", "ticket", "ticket/PAY-1", "preview",
		"preview/dev/123", "preview/production/123", "husky", "husky/adhoc", "refs/tags/test"} {
		t.Run(name, func(t *testing.T) {
			protected := update
			protected.Ref, protected.ExpectedSHA = "refs/heads/"+name, ""
			previousChecks := checks
			authorized = protected
			if err := cas(protected); err == nil || checks != previousChecks {
				t.Fatalf("protected name reached Git authorization: err=%v, checks=%d", err, checks-previousChecks)
			}
		})
	}

	authorized = update
	git(t, remote, "update-ref", ref, other, base)
	if err := cas(update); !errors.Is(err, provider.ErrRefChanged) || git(t, remote, "rev-parse", ref) != other {
		t.Fatalf("CAS must preserve an external update: %v", err)
	}
	git(t, remote, "update-ref", ref, base, other)
	if err := cas(update); err != nil || git(t, remote, "rev-parse", ref) != candidate {
		t.Fatalf("retry did not write the deployed SHA: %v", err)
	}
	for _, name := range []string{"occupied", "deploy/staging/child"} {
		collision := provider.RefUpdate{Ref: "refs/heads/" + name, NewSHA: candidate, SuccessRunID: "run-2"}
		authorized = collision
		if err := cas(collision); err == nil {
			t.Fatalf("Git accepted a namespace collision for %q", collision.Ref)
		}
	}
	if got := git(t, remote, "rev-parse", "refs/heads/main", "refs/heads/release/base", "refs/heads/ticket/PAY-1"); got != base+"\n"+base+"\n"+other {
		t.Fatalf("base or ticket refs were modified: %s", got)
	}
}
