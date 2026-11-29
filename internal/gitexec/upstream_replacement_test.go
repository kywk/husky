package gitexec_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"husky/internal/domain"
	"husky/internal/gitexec"
)

func TestAC08UpstreamReplacement(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	remote, seed := filepath.Join(root, "remote.git"), filepath.Join(root, "seed")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	git(t, root, "init", "--bare", "--template=", "--initial-branch=main", remote)
	git(t, root, "init", "--template=", "--initial-branch=main", seed)
	git(t, seed, "config", "user.name", "Husky test")
	git(t, seed, "config", "user.email", "test@localhost")
	base := commit(t, seed, map[string]string{"main.txt": "main\n"})
	cards := make(map[string]domain.CardSnapshot)
	for _, name := range []string{"release-a", "release-b", "sit", "dev"} {
		branch := "ticket/" + name
		git(t, seed, "switch", "-c", branch, base)
		cards[name] = domain.CardSnapshot{
			CardID:        name,
			BranchRef:     "refs/heads/" + branch,
			SHA:           commit(t, seed, map[string]string{name + ".txt": name + "\n"}),
			BranchPresent: true,
		}
	}
	git(t, seed, "push", "--all", remote)

	repo := domain.RepositoryID{Provider: "gitlab", Instance: "local", ProjectID: "ac08"}
	executor := gitexec.New(func(context.Context, domain.RepositoryID) (gitexec.Repository, error) {
		return gitexec.Repository{Remote: remote}, nil
	})
	build := func(target, run string, upstream *domain.UpstreamSnapshot, card domain.CardSnapshot) *domain.UpstreamSnapshot {
		t.Helper()
		ref := "refs/heads/preview/" + target + "/" + run
		sha, err := executor.Build(ctx, repo, ref, domain.RunSnapshot{
			BaseSHA: base, Upstream: upstream, Cards: []domain.CardSnapshot{card},
		}, func(step domain.MergeStep) error {
			if step.Status != domain.StepMerged {
				t.Fatalf("%s returned step %+v", ref, step)
			}
			return nil
		})
		if err != nil || sha == "" {
			t.Fatalf("build %s returned candidate=%q, err=%v", ref, sha, err)
		}
		return &domain.UpstreamSnapshot{RunID: run, DeploymentID: "local-" + run, SHA: sha}
	}
	assertTree := func(label, sha string, contents ...string) {
		t.Helper()
		want := make([]string, 0, len(contents))
		for _, content := range contents {
			path := content + ".txt"
			want = append(want, path)
			if got := git(t, remote, "show", sha+":"+path); got != content {
				t.Fatalf("%s %s = %q, want %q", label, path, got, content)
			}
		}
		slices.Sort(want)
		tree := strings.Split(git(t, remote, "ls-tree", "-r", "--name-only", sha), "\n")
		if !slices.Equal(tree, want) {
			t.Fatalf("%s tree = %v, want %v", label, tree, want)
		}
		t.Logf("%s %s files %v", label, sha, tree)
	}

	for _, version := range []string{"a", "b"} {
		release := "release-" + version
		uat := build("release/"+version, "uat-"+version, nil, cards[release])
		sit := build("sit", "sit-"+version, uat, cards["sit"])
		dev := build("dev", "dev-"+version, sit, cards["dev"])
		assertTree("SIT after "+release, sit.SHA, "main", release, "sit")
		assertTree("DEV after "+release, dev.SHA, "main", release, "sit", "dev")
	}
	if main := git(t, remote, "rev-parse", "refs/heads/main"); main != base {
		t.Fatalf("main moved from %s to %s", base, main)
	}
}
