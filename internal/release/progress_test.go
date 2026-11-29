package release

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"husky/internal/domain"
	"husky/internal/gitexec"
	"husky/internal/provider"
)

func TestRecoverMainFromGitHistory(t *testing.T) {
	fixture := newReleaseGit(t)
	ctx := context.Background()
	j := job{phase: phaseApplyingMain, candidate: candidate{
		Approval: Approval{SHA: fixture.candidate}, Snapshot: domain.RunSnapshot{BaseSHA: fixture.base},
	}}
	if err := fixture.executor.CompareAndSwapRef(ctx, fixture.repo, provider.RefUpdate{
		Ref: "refs/heads/main", ExpectedSHA: fixture.base, NewSHA: fixture.candidate, RequireFastForward: true,
	}); err != nil {
		t.Fatalf("fast-forward main: %v", err)
	}
	if current := fixture.main(t); current != fixture.candidate {
		t.Fatalf("main = %s, want %s", current, fixture.candidate)
	}
	fixture.advanceMain(t)
	current := fixture.main(t)
	if got, err := decideMain(ctx, fixture.executor, fixture.repo, j, current); err != nil || got != mainAlreadyApplied {
		t.Fatalf("recover after main advanced from the candidate: %v, %v", got, err)
	}
	j.phase = phaseQueued
	if got, err := decideMain(ctx, fixture.executor, fixture.repo, j, current); err != nil || got != revalidateMain {
		t.Fatalf("a fresh publish must revalidate after main drift: %v, %v", got, err)
	}
}

type releaseGit struct {
	remote, base, candidate, next, unrelated string
	repo                                     domain.RepositoryID
	executor                                 *gitexec.Executor
}

func newReleaseGit(t *testing.T) releaseGit {
	t.Helper()
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root := t.TempDir()
	remote, seed := filepath.Join(root, "remote.git"), filepath.Join(root, "seed")
	gitCommand(t, root, "init", "--bare", "--initial-branch=main", remote)
	gitCommand(t, root, "init", "--initial-branch=main", seed)
	gitCommand(t, seed, "config", "user.name", "Husky release test")
	gitCommand(t, seed, "config", "user.email", "release@localhost")
	commit := func(message string) string {
		gitCommand(t, seed, "commit", "--allow-empty", "-m", message)
		return gitCommand(t, seed, "rev-parse", "HEAD")
	}
	base := commit("base")
	gitCommand(t, seed, "switch", "-c", "ticket/REL-5")
	candidate := commit("approved candidate")
	gitCommand(t, seed, "switch", "-c", "after-release")
	next := commit("newer main")
	gitCommand(t, seed, "switch", "-c", "external", base)
	unrelated := commit("different change")
	gitCommand(t, seed, "push", remote, "--all")
	repo := domain.RepositoryID{Provider: "gitlab", Instance: "test", ProjectID: "1"}
	executor := gitexec.New(func(context.Context, domain.RepositoryID) (gitexec.Repository, error) {
		return gitexec.Repository{Remote: remote}, nil
	})
	return releaseGit{remote: remote, base: base, candidate: candidate, next: next, unrelated: unrelated, repo: repo, executor: executor}
}

func (g releaseGit) main(t *testing.T) string {
	t.Helper()
	return gitCommand(t, g.remote, "rev-parse", "refs/heads/main")
}

func (g releaseGit) advanceMain(t *testing.T) {
	t.Helper()
	gitCommand(t, g.remote, "update-ref", "refs/heads/main", g.next, g.candidate)
}

func gitCommand(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s (%v)", args, out, err)
	}
	return strings.TrimSpace(string(out))
}
