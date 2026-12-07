package gitexec_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"io/fs"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"husky/internal/domain"
	"husky/internal/gitexec"
	"husky/internal/provider"
)

func useCache(t *testing.T, executor *gitexec.Executor, dir string) *gitexec.Cache {
	t.Helper()
	cache, err := gitexec.OpenCache(dir)
	if err != nil {
		t.Fatal(err)
	}
	executor.UseCache(cache)
	return cache
}

func TestOpenCacheRequiresPrivateDirectory(t *testing.T) {
	shared := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(shared, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"relative/cache", shared} {
		if _, err := gitexec.OpenCache(dir); err == nil {
			t.Fatalf("accepted %q", dir)
		}
	}
	created := filepath.Join(t.TempDir(), "new")
	if _, err := gitexec.OpenCache(created); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(created); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("created cache directory: %v, %v", info, err)
	}
}

// HD-AC10：以真實 smart HTTP 比對啟用前後的 SHA 與傳輸量。
func TestCacheReusesObjectsAndRecovers(t *testing.T) {
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root := t.TempDir()
	repos, seed, cacheDir := filepath.Join(root, "repos"), filepath.Join(root, "seed"), filepath.Join(root, "cache")
	remote := filepath.Join(repos, "payments.git")
	git(t, root, "init", "--bare", "--template=", "--initial-branch=main", remote)
	git(t, remote, "config", "http.receivepack", "true")
	git(t, root, "init", "--template=", "--initial-branch=main", seed)
	git(t, seed, "config", "user.name", "Husky test")
	git(t, seed, "config", "user.email", "test@localhost")
	history := make([]byte, 1<<20)
	if _, err := rand.Read(history); err != nil {
		t.Fatal(err)
	}
	base := commit(t, seed, map[string]string{"history.bin": string(history)})
	git(t, seed, "switch", "-c", "ticket/PAY-1")
	first := commit(t, seed, map[string]string{"first.txt": "first"})
	git(t, seed, "switch", "-c", "ticket/PAY-2", base)
	second := commit(t, seed, map[string]string{"second.txt": "second"})
	git(t, seed, "push", remote, "--all")

	backend, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	const token = "git-cache-fixture-token"
	var sent atomic.Int64
	handler := &cgi.Handler{Path: backend, Args: []string{"http-backend"}, Env: []string{
		"GIT_PROJECT_ROOT=" + repos, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
	}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, password, ok := r.BasicAuth(); !ok || password != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if protocol := r.Header.Get("Git-Protocol"); protocol != "" {
			clone := *handler
			clone.Env = append(clone.Env[:len(clone.Env):len(clone.Env)], "GIT_PROTOCOL="+protocol)
			clone.ServeHTTP(countingWriter{w, &sent}, r)
			return
		}
		handler.ServeHTTP(countingWriter{w, &sent}, r)
	}))
	defer server.Close()

	var path atomic.Value
	path.Store("/payments.git")
	newExecutor := func() *gitexec.Executor {
		return gitexec.New(func(context.Context, domain.RepositoryID) (gitexec.Repository, error) {
			return gitexec.Repository{Remote: server.URL + path.Load().(string), HTTPToken: token}, nil
		})
	}
	id := domain.RepositoryID{Provider: "gitlab", Instance: "local", ProjectID: "42"}
	snapshot := domain.RunSnapshot{BaseSHA: base, Cards: []domain.CardSnapshot{
		{CardID: "1", BranchRef: "refs/heads/ticket/PAY-1", SHA: first, BranchPresent: true},
		{CardID: "2", BranchRef: "refs/heads/ticket/PAY-2", SHA: second, BranchPresent: true},
	}}
	build := func(executor *gitexec.Executor, run string, snapshot domain.RunSnapshot) (string, []domain.MergeStep, int64) {
		t.Helper()
		before := sent.Load()
		var steps []domain.MergeStep
		sha, err := executor.Build(t.Context(), id, "refs/heads/preview/lines/"+run, snapshot, func(step domain.MergeStep) error {
			steps = append(steps, step)
			return nil
		})
		if err != nil || sha == "" {
			t.Fatalf("build %s: %q, %v", run, sha, err)
		}
		return sha, steps, sent.Load() - before
	}

	want, wantSteps, uncached := build(newExecutor(), "plain", snapshot)
	executor := newExecutor()
	cache := useCache(t, executor, cacheDir)
	check := func(run string, reuse bool) {
		t.Helper()
		sha, steps, bytes := build(executor, run, snapshot)
		if sha != want || !reflect.DeepEqual(steps, wantSteps) {
			t.Fatalf("%s: sha=%s steps=%+v, want %s %+v", run, sha, steps, want, wantSteps)
		}
		t.Logf("%s: %d bytes (uncached %d)", run, bytes, uncached)
		if reuse && bytes > 64<<10 {
			t.Fatalf("%s transferred %d bytes; history was sent again", run, bytes)
		}
	}
	check("cold", false)
	check("warm", true)

	// 改名：同一專案 ID 沿用快取。
	renamed := filepath.Join(repos, "billing.git")
	if err := os.Rename(remote, renamed); err != nil {
		t.Fatal(err)
	}
	remote = renamed
	path.Store("/billing.git")
	check("renamed", true)

	before := sent.Load()
	if err := executor.CompareAndSwapRef(t.Context(), id, provider.RefUpdate{Ref: "refs/heads/main", ExpectedSHA: base, NewSHA: want, RequireFastForward: true}); err != nil {
		t.Fatal(err)
	}
	if bytes := sent.Load() - before; bytes > 64<<10 {
		t.Fatalf("publish transferred %d bytes", bytes)
	}
	git(t, remote, "update-ref", "refs/heads/main", base)

	err = filepath.WalkDir(cacheDir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(file)
		encoded := base64.StdEncoding.EncodeToString([]byte("oauth2:" + token))
		for _, secret := range []string{token, encoded, server.URL} {
			if strings.Contains(string(content), secret) {
				t.Errorf("%s stores %q", file, secret)
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	mirrors, err := filepath.Glob(filepath.Join(cacheDir, "*.git"))
	if err != nil || len(mirrors) != 1 {
		t.Fatalf("mirrors = %v, %v", mirrors, err)
	}
	mirror := mirrors[0]

	// 同時操作與整理：使用中的鏡像不整理，整理中的鏡像改走隔離 checkout。
	var group sync.WaitGroup
	for _, run := range []string{"parallel-1", "parallel-2", "parallel-3"} {
		group.Add(1)
		go func() {
			defer group.Done()
			sha, err := executor.Build(t.Context(), id, "refs/heads/preview/lines/"+run, snapshot, func(domain.MergeStep) error { return nil })
			if sha != want || err != nil {
				t.Errorf("%s: %s, %v", run, sha, err)
			}
		}()
	}
	if err := cache.Tidy(t.Context()); err != nil {
		t.Fatal(err)
	}
	group.Wait()
	if err := cache.Tidy(t.Context()); err != nil {
		t.Fatal(err)
	}
	check("tidied", true)
	lock, err := os.OpenFile(strings.TrimSuffix(mirror, ".git")+".use.lock", os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	check("while-tidying", false)
	lock.Close()

	damage := map[string]func(){
		"truncated-objects": func() {
			err := filepath.WalkDir(filepath.Join(mirror, "objects"), func(file string, entry fs.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				if err := os.Chmod(file, 0o600); err != nil {
					return err
				}
				return os.Truncate(file, 20)
			})
			if err != nil {
				t.Fatal(err)
			}
		},
		"broken-config": func() {
			if err := os.WriteFile(filepath.Join(mirror, "config"), []byte("[broken"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"stale-ref-lock": func() {
			git(t, seed, "switch", "ticket/PAY-1")
			commit(t, seed, map[string]string{"later.txt": "later"})
			git(t, seed, "push", remote, "ticket/PAY-1")
			locks := filepath.Join(mirror, "refs", "heads", "ticket")
			if err := os.MkdirAll(locks, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(locks, "PAY-1.lock"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, harm := range damage {
		harm()
		check(name, false)
		check(name+"-rebuilt", false)
		check(name+"-warm", true)
	}

	// 遠端已不存在的 commit 不得靠快取組出結果。
	git(t, remote, "update-ref", "-d", "refs/heads/ticket/PAY-2")
	for _, ref := range strings.Fields(git(t, remote, "for-each-ref", "--format=%(refname)", "refs/heads/preview/")) {
		git(t, remote, "update-ref", "-d", ref)
	}
	git(t, remote, "reflog", "expire", "--expire=now", "--all")
	git(t, remote, "gc", "--quiet", "--prune=now")
	snapshot.Cards[1].BranchRef = "refs/heads/ticket/PAY-1"
	for name, target := range map[string]*gitexec.Executor{"plain": newExecutor(), "cached": executor} {
		var statuses []domain.MergeStepStatus
		sha, err := target.Build(t.Context(), id, "refs/heads/preview/lines/gone-"+name, snapshot, func(step domain.MergeStep) error {
			statuses = append(statuses, step.Status)
			return nil
		})
		if sha != "" || err == nil || !reflect.DeepEqual(statuses, []domain.MergeStepStatus{domain.StepMerged, domain.StepFailed}) {
			t.Fatalf("%s built a missing commit: %q, %v, %v", name, sha, statuses, err)
		}
	}
}

type countingWriter struct {
	http.ResponseWriter
	total *atomic.Int64
}

func (w countingWriter) Write(p []byte) (int, error) {
	w.total.Add(int64(len(p)))
	return w.ResponseWriter.Write(p)
}
