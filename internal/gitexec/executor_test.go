package gitexec_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"husky/internal/domain"
	"husky/internal/gitexec"
	"husky/internal/provider"
)

func TestExecutorRejectsInvalidBaseRef(t *testing.T) {
	for _, ref := range []string{
		"main",
		"refs/tags/release",
		"refs/heads/",
		"refs/heads/HEAD",
		"refs/heads/refs/heads/main",
		"refs/heads/release//main",
		"refs/heads/husky",
		"refs/heads/husky/dev",
		"refs/heads/preview",
		"refs/heads/preview/lines/run",
	} {
		t.Run(ref, func(t *testing.T) {
			executor := gitexec.New(func(context.Context, domain.RepositoryID) (gitexec.Repository, error) {
				return gitexec.Repository{BaseRef: ref}, nil
			})
			err := executor.CompareAndSwapRef(t.Context(), domain.RepositoryID{}, provider.RefUpdate{})
			if err == nil || !strings.Contains(err.Error(), "invalid base branch ref") {
				t.Fatalf("invalid base ref %q returned %v", ref, err)
			}
		})
	}
}

func TestExecutorLocalRepository(t *testing.T) {
	t.Run("isolated", func(t *testing.T) { testExecutorLocalRepository(t, false) })
	t.Run("cached", func(t *testing.T) { testExecutorLocalRepository(t, true) })
}

func testExecutorLocalRepository(t *testing.T, cached bool) {
	ctx := context.Background()
	root := t.TempDir()
	remote, seed, scratch := filepath.Join(root, "remote.git"), filepath.Join(root, "seed"), filepath.Join(root, "scratch")
	if err := os.Mkdir(scratch, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", scratch)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z")
	git(t, root, "init", "--bare", "--initial-branch=main", remote)
	git(t, root, "init", "--initial-branch=main", seed)
	git(t, seed, "config", "user.name", "Husky test")
	git(t, seed, "config", "user.email", "test@localhost")

	const shared = "shared space.txt"
	initial := commit(t, seed, map[string]string{shared: "base\n", "upstream-conflict.txt": "base\n"})
	git(t, seed, "switch", "-c", "husky/release/20261205", initial)
	badUpstream := commit(t, seed, map[string]string{"upstream-conflict.txt": "deployed\n"})
	git(t, seed, "switch", "main")
	base := commit(t, seed, map[string]string{"upstream-conflict.txt": "main\n"})
	git(t, seed, "switch", "-c", "ticket/PAY-123-api", base)
	first := commit(t, seed, map[string]string{shared: "first card\n"})
	later := commit(t, seed, map[string]string{"later.txt": "post-snapshot change\n"})
	git(t, seed, "switch", "-c", "ticket/PAY-456-api", base)
	second := commit(t, seed, map[string]string{shared: "conflicting card\n"})
	git(t, seed, "switch", "-c", "ticket/PAY-789-api", base)
	third := commit(t, seed, map[string]string{"third.txt": "third card\n"})
	git(t, seed, "switch", "-c", "husky/release/20261212", third)
	upstream := commit(t, seed, map[string]string{"upstream.txt": "confirmed deployment\n"})
	git(t, seed, "push", remote, "--all")

	repoID := domain.RepositoryID{Provider: "gitlab", Instance: "test", ProjectID: "payments"}
	executor := gitexec.New(func(_ context.Context, repo domain.RepositoryID) (gitexec.Repository, error) {
		if repo != repoID {
			return gitexec.Repository{}, fmt.Errorf("unknown repository %v", repo)
		}
		return gitexec.Repository{Remote: remote}, nil
	})
	if cached {
		useCache(t, executor, filepath.Join(root, "cache"))
	}
	readRef := func(ref string) string {
		return git(t, remote, "for-each-ref", "--format=%(objectname)", ref)
	}
	var steps []domain.MergeStep
	build := func(ref string, snapshot domain.RunSnapshot, want ...domain.MergeStepStatus) string {
		t.Helper()
		steps = nil
		candidate, err := executor.Build(ctx, repoID, ref, snapshot, func(step domain.MergeStep) error {
			steps = append(steps, step)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		var statuses []domain.MergeStepStatus
		for _, step := range steps {
			statuses = append(statuses, step.Status)
		}
		if !slices.Equal(statuses, want) {
			t.Fatalf("steps = %+v, want statuses %v", steps, want)
		}
		if got := readRef(ref); got != candidate {
			t.Fatalf("preview = %q, want %q", got, candidate)
		}
		return candidate
	}
	snapshot := domain.RunSnapshot{
		ListRevision: 4,
		BaseSHA:      base,
		Cards: []domain.CardSnapshot{
			{CardID: "card-pay-123", BranchRef: "refs/heads/ticket/PAY-123-api", SHA: first, BranchPresent: true},
			{CardID: "card-pay-456", BranchRef: "refs/heads/ticket/PAY-456-api", SHA: second, BranchPresent: true},
			{CardID: "card-pay-789", BranchRef: "refs/heads/ticket/PAY-789-api", SHA: third, BranchPresent: true},
		},
	}

	blocked := build("refs/heads/preview/release/20261212/2", snapshot, domain.StepMerged, domain.StepConflict)
	if blocked != "" || steps[0].ResultSHA == "" || steps[0].InputSHA != first ||
		steps[1].CardID != "card-pay-456" || !slices.Equal(steps[1].ConflictFiles, []string{shared}) {
		t.Fatalf("card conflict returned %q with steps %+v", blocked, steps)
	}
	snapshot.Upstream = &domain.UpstreamSnapshot{RunID: "1", DeploymentID: "uat-1", SHA: badUpstream}
	blocked = build("refs/heads/preview/sit/3", snapshot, domain.StepConflict)
	if blocked != "" || steps[0].Kind != domain.StepUpstream || steps[0].CardID != "" ||
		!slices.Equal(steps[0].ConflictFiles, []string{"upstream-conflict.txt"}) {
		t.Fatalf("upstream conflict returned %q with steps %+v", blocked, steps)
	}
	snapshot.Upstream = nil
	git(t, remote, "update-ref", "-d", snapshot.Cards[2].BranchRef, third)
	missing := domain.RunSnapshot{BaseSHA: base, Cards: snapshot.Cards[2:]}
	if result := build("refs/heads/preview/dev/4", missing, domain.StepMissingBranch); result != "" || steps[0].InputSHA != third {
		t.Fatalf("missing branch returned %q with steps %+v", result, steps)
	}
	git(t, remote, "update-ref", snapshot.Cards[2].BranchRef, third)

	git(t, seed, "switch", "ticket/PAY-456-api")
	snapshot.Cards[1].SHA = commit(t, seed, map[string]string{shared: "base\n", "second.txt": "resolved card\n"})
	git(t, seed, "push", remote, snapshot.Cards[1].BranchRef)
	snapshot.Upstream = &domain.UpstreamSnapshot{RunID: "2", DeploymentID: "uat-2", SHA: upstream}
	if err := os.WriteFile(filepath.Join(seed, "dirty.txt"), []byte("untouched\n"), 0600); err != nil {
		t.Fatal(err)
	}
	seedStatus := git(t, seed, "status", "--porcelain=v1", "--branch")

	const abortedRef = "refs/heads/preview/sit/5"
	recordFailed := errors.New("cannot store step")
	recorded := 0
	aborted, err := executor.Build(ctx, repoID, abortedRef, snapshot, func(domain.MergeStep) error {
		recorded++
		return recordFailed
	})
	if !errors.Is(err, recordFailed) || aborted != "" || recorded != 1 || readRef(abortedRef) != "" {
		t.Fatalf("recorder failure returned candidate=%q, calls=%d, err=%v", aborted, recorded, err)
	}

	const preview = "refs/heads/preview/sit/6"
	candidate := build(preview, snapshot, domain.StepMerged, domain.StepMerged, domain.StepMerged, domain.StepMerged)
	if candidate == "" || steps[0].Kind != domain.StepUpstream || steps[0].InputSHA != upstream ||
		steps[3].InputSHA != third || steps[3].ResultSHA != steps[2].ResultSHA || steps[3].ResultSHA != candidate {
		t.Fatalf("ordered build returned %q with steps %+v", candidate, steps)
	}
	for path, want := range map[string]string{shared: "first card", "upstream.txt": "confirmed deployment", "second.txt": "resolved card", "third.txt": "third card"} {
		if got := git(t, remote, "show", candidate+":"+path); got != want {
			t.Fatalf("candidate file %s = %q, want %q", path, got, want)
		}
	}
	if files := strings.Fields(git(t, remote, "ls-tree", "--name-only", candidate)); slices.Contains(files, "later.txt") {
		t.Fatalf("candidate followed the advanced branch tip: %v", files)
	}
	if got, want := git(t, remote, "show", "-s", "--format=%ct", candidate), git(t, remote, "show", "-s", "--format=%ct", first); got != want {
		t.Fatalf("candidate timestamp = %s, want stable parent timestamp %s", got, want)
	}
	originalSteps := steps
	git(t, remote, "update-ref", "-d", snapshot.Cards[2].BranchRef, third)
	replayed := build(preview, snapshot, domain.StepMerged, domain.StepMerged, domain.StepMerged, domain.StepMerged)
	if replayed != candidate || !reflect.DeepEqual(steps, originalSteps) {
		t.Fatalf("replayed candidate=%q and steps=%+v, want %q and %+v", replayed, steps, candidate, originalSteps)
	}
	git(t, remote, "update-ref", snapshot.Cards[2].BranchRef, third)
	const emptyPreview = "refs/heads/preview/release/20261212/7"
	empty := domain.RunSnapshot{BaseSHA: base}
	if got := build(emptyPreview, empty); got != base {
		t.Fatalf("empty candidate = %q, want base %q", got, base)
	}
	if got := build(emptyPreview, empty); got != base {
		t.Fatalf("replayed empty candidate = %q, want base %q", got, base)
	}
	recorded = 0
	if got, err := executor.Build(ctx, repoID, emptyPreview, snapshot, func(domain.MergeStep) error { recorded++; return nil }); got != "" || !errors.Is(err, provider.ErrRefChanged) || recorded != 0 || readRef(emptyPreview) != base {
		t.Fatalf("reused preview returned candidate=%q, calls=%d, err=%v", got, recorded, err)
	}

	const fixed = "refs/heads/husky/sit"
	const main = "refs/heads/main"
	const production = "refs/heads/preview/production/publish-1"
	update := func(ref, old, new string, ff bool) error {
		return executor.CompareAndSwapRef(ctx, repoID, provider.RefUpdate{Ref: ref, ExpectedSHA: old, NewSHA: new, RequireFastForward: ff})
	}
	if err := update(fixed, "", candidate, false); err != nil || readRef(fixed) != candidate {
		t.Fatalf("publish fixed ref: %v", err)
	}
	if err := update(fixed, "", candidate, false); !errors.Is(err, provider.ErrRefChanged) {
		t.Fatalf("existing fixed ref appeared absent: %v", err)
	}
	type refResult struct {
		sha string
		err error
	}
	results := make(chan refResult, 2)
	for _, next := range []string{badUpstream, later} {
		go func() { results <- refResult{sha: next, err: update(fixed, candidate, next, false)} }()
	}
	firstUpdate, secondUpdate := <-results, <-results
	if firstUpdate.err != nil {
		firstUpdate, secondUpdate = secondUpdate, firstUpdate
	}
	if firstUpdate.err != nil || !errors.Is(secondUpdate.err, provider.ErrRefChanged) || readRef(fixed) != firstUpdate.sha {
		t.Fatalf("concurrent fixed ref writes returned %+v and %+v", firstUpdate, secondUpdate)
	}
	if err := update(snapshot.Cards[0].BranchRef, later, candidate, true); err == nil || readRef(snapshot.Cards[0].BranchRef) != later {
		t.Fatalf("unmanaged branch accepted an update: %v", err)
	}
	if err := update(main, base, candidate, false); err == nil || readRef(main) != base {
		t.Fatalf("main accepted an update without fast-forward requirement: %v", err)
	}
	if err := update(main, base, badUpstream, true); err == nil || readRef(main) != base {
		t.Fatalf("main accepted a divergent update: %v", err)
	}
	if err := update(main, base, candidate, true); err != nil || readRef(main) != candidate {
		t.Fatalf("fast-forward main: %v", err)
	}
	if err := update(main, base, candidate, true); !errors.Is(err, provider.ErrRefChanged) {
		t.Fatalf("main drift was not reported as a ref change: %v", err)
	}
	if err := update(production, "", candidate, false); err != nil || readRef(production) != candidate {
		t.Fatalf("pin production candidate: %v", err)
	}
	if err := update(production, candidate, later, false); err == nil || readRef(production) != candidate {
		t.Fatalf("production preview accepted an overwrite: %v", err)
	}
	if err := update(preview, base, "", false); !errors.Is(err, provider.ErrRefChanged) || readRef(preview) != candidate {
		t.Fatalf("stale preview cleanup was not rejected: %v", err)
	}
	if err := update(preview, candidate, "", false); err != nil || readRef(preview) != "" {
		t.Fatalf("clean up preview: %v", err)
	}
	const legacyPreview = "refs/heads/preview/qas/legacy"
	const legacyFixed = "refs/heads/husky/qas"
	if got := build(legacyPreview, empty); got != base {
		t.Fatalf("resume legacy preview = %q, want %q", got, base)
	}
	if err := update(legacyFixed, "", base, false); err != nil || readRef(legacyFixed) != base {
		t.Fatalf("sync legacy fixed ref: %v", err)
	}
	if err := update(legacyPreview, base, "", false); err != nil || readRef(legacyPreview) != "" {
		t.Fatalf("clean up legacy preview: %v", err)
	}
	tree := git(t, remote, "rev-parse", candidate+"^{tree}")
	advancedMain := git(t, remote, "-c", "user.name=Husky test", "-c", "user.email=test@localhost",
		"commit-tree", tree, "-p", candidate, "-m", "subsequent main change")
	git(t, remote, "update-ref", main, advancedMain, candidate)
	if ok, err := executor.IsAncestor(ctx, repoID, candidate, readRef(main)); !ok || err != nil || readRef(production) != candidate {
		t.Fatalf("recover promoted candidate after main moved: ancestor=%t, err=%v", ok, err)
	}
	if ok, err := executor.IsAncestor(ctx, repoID, later, advancedMain); ok || err != nil {
		t.Fatalf("unmerged commit was treated as an ancestor: ancestor=%t, err=%v", ok, err)
	}
	if err := update(production, candidate, "", false); err != nil || readRef(production) != "" {
		t.Fatalf("clean up production preview: %v", err)
	}
	if got := git(t, seed, "status", "--porcelain=v1", "--branch"); got != seedStatus {
		t.Fatalf("seed checkout changed from %q to %q", seedStatus, got)
	}
	if dirs, err := os.ReadDir(scratch); err != nil || len(dirs) != 0 {
		t.Fatalf("temporary checkouts remain: %v, err=%v", dirs, err)
	}
}

func commit(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for path, content := range files {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "add", "--all")
	git(t, dir, "commit", "-m", "test fixture")
	return git(t, dir, "rev-parse", "HEAD")
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %q: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
