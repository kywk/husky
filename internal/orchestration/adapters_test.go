package orchestration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"husky/internal/domain"
	"husky/internal/gitexec"
	"husky/internal/gitlab"
	"husky/internal/provider"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Husky", "GIT_AUTHOR_EMAIL=husky@example.test",
		"GIT_COMMITTER_NAME=Husky", "GIT_COMMITTER_EMAIL=husky@example.test", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestPostgresGitLabAdapterAndRealGitRefRecovery(t *testing.T) {
	f := testPostgres(t)
	temp := t.TempDir()
	bare, source := filepath.Join(temp, "remote.git"), filepath.Join(temp, "source")
	gitOutput(t, temp, "init", "--bare", "--initial-branch=main", bare)
	gitOutput(t, temp, "init", "--initial-branch=main", source)
	gitOutput(t, source, "commit", "--allow-empty", "-m", "base")
	gitOutput(t, source, "push", bare, "main")
	gitOutput(t, source, "switch", "-c", "ticket/PAY-1")
	check(t, os.WriteFile(filepath.Join(source, "change.txt"), []byte("ticket payload"), 0o600))
	gitOutput(t, source, "add", "change.txt")
	gitOutput(t, source, "commit", "-m", "ticket")
	ticketSHA := gitOutput(t, source, "rev-parse", "HEAD")
	gitOutput(t, source, "push", bare, "ticket/PAY-1")

	git := gitexec.New(func(context.Context, domain.RepositoryID) (gitexec.Repository, error) {
		return gitexec.Repository{Remote: bare}, nil
	})
	type variable struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	var wire struct {
		Ref       string     `json:"ref"`
		Variables []variable `json:"variables"`
	}
	posts, visible := 0, false
	vars := map[string]string{}
	digest := strings.Repeat("a", 64)
	now := func() string { return f.now.Format(time.RFC3339Nano) }
	httpClient := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v4/projects/42")
		status, value := http.StatusOK, any([]any{})
		switch {
		case path == "/environments":
		case strings.HasPrefix(path, "/repository/branches/"):
			name := strings.TrimPrefix(path, "/repository/branches/")
			head := gitOutput(t, bare, "rev-parse", "refs/heads/"+name)
			value = map[string]any{"name": name, "commit": map[string]string{"id": head}}
		case path == "/pipeline" && r.Method == http.MethodPost:
			posts++
			check(t, json.NewDecoder(r.Body).Decode(&wire))
			for _, entry := range wire.Variables {
				vars[entry.Key] = entry.Value
			}
			status, value = http.StatusServiceUnavailable, map[string]string{"message": "response lost after accepting request"}
		case path == "/pipelines":
			if visible {
				if want := "husky:" + vars["HUSKY_OPERATION_ID"]; r.URL.Query().Get("name") != want {
					t.Fatalf("pipeline lookup did not use operation %s: %s", want, r.URL)
				}
				value = []any{map[string]any{
					"id": 10, "project_id": 42, "name": r.URL.Query().Get("name"), "source": "api",
					"ref": wire.Ref, "sha": vars["HUSKY_CANDIDATE_SHA"], "status": "success",
					"web_url": "https://git.example.test/pipelines/10", "created_at": now(),
				}}
			}
		case path == "/pipelines/10/variables":
			value = wire.Variables
		case path == "/deployments":
			if visible && r.URL.Query().Get("environment") == vars["HUSKY_ENVIRONMENT"] {
				value = []any{map[string]any{
					"id": 12, "ref": wire.Ref, "sha": vars["HUSKY_CANDIDATE_SHA"], "status": "success",
					"environment": map[string]string{"name": vars["HUSKY_ENVIRONMENT"]},
					"deployable":  map[string]any{"id": 14, "status": "success", "finished_at": now(), "pipeline": map[string]int{"id": 10}},
				}}
			}
		case path == "/jobs/14/artifacts/husky-deployment.json":
			value = map[string]string{
				"operation_id": vars["HUSKY_OPERATION_ID"], "run_id": vars["HUSKY_RUN_ID"], "candidate_sha": vars["HUSKY_CANDIDATE_SHA"],
				"environment": vars["HUSKY_ENVIRONMENT"], "artifact_id": "sha256:" + digest, "artifact_sha256": digest,
			}
		default:
			t.Fatalf("unexpected GitLab request: %s %s", r.Method, r.URL)
		}
		body, err := json.Marshal(value)
		return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}}, err
	})}
	client := gitlab.New(httpClient, func(context.Context, domain.RepositoryID) (gitlab.Connection, error) {
		return gitlab.Connection{BaseURL: "https://git.example.test", AccessToken: "fixture-token"}, nil
	}, nil)
	restart := func() {
		f.work = f.withProviders(client, git, gitlab.NewCI(client, NewStore(f.db.Pool())))
	}
	restart()
	f.initializeEnvironments()
	release := f.release("A", 3)
	f.card(release, "PAY-1", ticketSHA, 0)
	f.queue(release, true)
	f.now = f.now.Add(10 * time.Second)
	run := f.buildNext(release)
	head := gitOutput(t, bare, "rev-parse", run.PreviewRef)
	if head != run.CandidateSHA || head == run.Snapshot.BaseSHA {
		t.Fatalf("preview %s did not contain the recorded candidate %s", head, run.CandidateSHA)
	}
	ancestor, err := git.IsAncestor(f.ctx, f.board.Repository.RepositoryID, ticketSHA, head)
	check(t, err)
	if !ancestor {
		t.Fatal("candidate did not include the ticket SHA")
	}
	f.phase(1)
	if got := f.run(run.ID); posts != 1 || got.Status != domain.RunAwaitingReconciliation ||
		vars["HUSKY_RUN_ID"] != run.ID || vars["HUSKY_OPERATION_ID"] != run.Deployments[0].OperationID ||
		vars["HUSKY_CANDIDATE_SHA"] != head || vars["HUSKY_ENVIRONMENT"] != "UAT" {
		t.Fatalf("dispatch did not use the durable Git candidate: %+v", got)
	}
	restart()
	f.now = f.now.Add(5 * time.Second)
	f.phase(1)
	visible = true
	f.now = f.now.Add(5 * time.Second)
	f.phase(1)
	if got := f.run(run.ID); got.Status != domain.RunRefSyncPending || got.Deployments[0].Evidence.ArtifactID != "sha256:"+digest {
		t.Fatalf("GitLab success evidence was not saved: %+v", got)
	}
	// Simulate a crash after a successful Git CAS and before acknowledging it in PostgreSQL.
	const fixed = "refs/heads/husky/release/A"
	check(t, git.CompareAndSwapRef(f.ctx, f.board.Repository.RepositoryID, provider.RefUpdate{Ref: fixed, NewSHA: head}))

	// GitLab no longer lists the deleted preview; reconciliation of a verified ref needs only Git reads.
	f.work = f.withProviders(localRefRepository{bare: bare}, git, gitlab.NewCI(client, NewStore(f.db.Pool())))
	f.phase(2)
	if got := f.run(run.ID); posts != 1 || got.Status != domain.RunSucceeded || gitOutput(t, bare, "rev-parse", fixed) != head {
		t.Fatalf("successful Git write did not recover without redeploy: %+v posts=%d", got, posts)
	}
	_, found, err := (localRefRepository{bare: bare}).LookupRef(f.ctx, f.board.Repository.RepositoryID, run.PreviewRef)
	check(t, err)
	if found {
		t.Fatal("preview still exists after fixed ref acknowledgement")
	}
}

func TestPostgresGitLabSkippedJobReleasesTarget(t *testing.T) {
	f, _, git := deploymentFixture(t)
	first, next := f.release("A", 3), f.release("B", 4)
	f.card(first, "PAY-1", sha("b"), 0)
	f.card(next, "PAY-2", sha("c"), 0)
	f.queue(first, true)
	f.now = f.now.Add(time.Second)
	f.queue(next, true)
	f.now = f.now.Add(10 * time.Second)

	var wire struct {
		Ref       string
		Variables []struct{ Key, Value string }
	}
	vars := map[string]string{}
	posts, pipelineStatus := 0, "running"
	pipeline := func() map[string]any {
		return map[string]any{
			"id": 9 + posts, "project_id": 42, "name": "husky:" + vars["HUSKY_OPERATION_ID"], "source": "api",
			"ref": wire.Ref, "sha": vars["HUSKY_CANDIDATE_SHA"], "status": pipelineStatus,
			"web_url": "https://git.example.test/pipelines/current", "created_at": f.now,
		}
	}
	httpClient := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v4/projects/42")
		var value any = []any{}
		switch {
		case path == "/environments":
			value = []map[string]any{{"id": 3, "name": "UAT", "state": "available"}}
		case strings.HasPrefix(path, "/repository/branches/"):
			name := strings.TrimPrefix(path, "/repository/branches/")
			value = map[string]any{"name": name, "commit": map[string]string{"id": f.repo.refs["refs/heads/"+name]}}
		case path == "/pipeline" && r.Method == http.MethodPost:
			check(t, json.NewDecoder(r.Body).Decode(&wire))
			for _, entry := range wire.Variables {
				vars[entry.Key] = entry.Value
			}
			posts++
			value = pipeline()
		case path == "/pipelines":
			if posts > 0 && r.URL.Query().Get("name") == "husky:"+vars["HUSKY_OPERATION_ID"] {
				value = []any{pipeline()}
			}
		case path == "/pipelines/10":
			value = pipeline()
		case path == "/pipelines/10/variables":
			value = wire.Variables
		case path == "/pipelines/10/jobs":
			value = []map[string]any{{"id": 14, "stage": "deploy", "status": "skipped", "started_at": nil}}
		case path == "/deployments":
			value = []map[string]any{{
				"id": 12, "ref": wire.Ref, "sha": vars["HUSKY_CANDIDATE_SHA"], "status": "skipped",
				"environment": map[string]any{"id": 3, "name": "UAT"},
				"deployable":  map[string]any{"id": 14, "status": "skipped", "started_at": nil, "pipeline": map[string]int{"id": 10}},
			}}
		default:
			t.Fatalf("unexpected GitLab request: %s %s", r.Method, r.URL)
		}
		body, err := json.Marshal(value)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}}, err
	})}
	client := gitlab.New(httpClient, func(context.Context, domain.RepositoryID) (gitlab.Connection, error) {
		return gitlab.Connection{BaseURL: "https://git.example.test", AllowAnonymous: true}, nil
	}, nil)
	f.work = f.withProviders(f.repo, git, gitlab.NewCI(client, f.store))

	run := f.buildNext(first)
	f.phase(1)
	f.now = f.now.Add(5 * time.Second)
	f.phase(1)
	check(t, f.work.Schedule(f.ctx))
	if env := f.environments()[domain.EnvUAT]; posts != 1 || env.Active == nil || env.Active.RunID != run.ID || len(env.Queue) != 1 {
		t.Fatalf("running pipeline did not retain its target: starts=%d environment=%+v", posts, env)
	}

	pipelineStatus = "success"
	f.now = f.now.Add(5 * time.Second)
	f.phase(3)
	if got := f.run(run.ID); got.Status != domain.RunFailed || got.Deployments[0].Status != domain.DeploymentCIFailed ||
		got.Deployments[0].Evidence != nil || git.fixedWrites != 0 {
		t.Fatalf("skipped deployment did not finish as a CI failure: %+v", got)
	}
	if env := f.environments()[domain.EnvUAT]; env.State != domain.EnvironmentEmpty || env.Active != nil || len(env.Queue) != 1 {
		t.Fatalf("skipped deployment did not release its target: %+v", env)
	}

	queued := f.buildNext(next)
	f.phase(1)
	if posts != 2 || vars["HUSKY_RUN_ID"] != queued.ID || queued.Environment != domain.EnvUAT {
		t.Fatalf("next work did not dispatch to the released target: starts=%d run=%+v", posts, queued)
	}
}

type localRefRepository struct {
	provider.Repository
	bare string
}

func (r localRefRepository) LookupRef(ctx context.Context, _ domain.RepositoryID, ref string) (string, bool, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", r.bare, "rev-parse", "--verify", "--quiet", ref)
	out, err := cmd.Output()
	if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 1 {
		return "", false, nil
	}
	return strings.TrimSpace(string(out)), err == nil, err
}
