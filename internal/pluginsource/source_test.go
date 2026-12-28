package pluginsource

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"husky/internal/domain"
)

func sample() record {
	return record{
		Event:     Event{BoardID: "board", LineID: "normal", StageID: "dev", SourceRunID: "child", AttemptID: "op", SHA: strings.Repeat("a", 40), PipelineID: "8"},
		candidate: "parent", instance: "host", project: "12", ref: "refs/heads/test", environment: "SIT", logical: "SIT", owners: 1,
		config: domain.TargetConfig{TargetID: "shared", Environment: "SIT", ConfigurationRevision: 1},
		topology: domain.DeploymentTopology{
			Targets: []domain.DeploymentTarget{{ID: "shared", Environment: "SIT"}},
			Lines: []domain.DeploymentLine{
				{ID: "hotfix", Stages: []domain.DeploymentStage{{ID: "other", Kind: "deploy", TargetID: "shared"}}},
				{ID: "normal", Stages: []domain.DeploymentStage{{ID: "dev", Kind: "deploy", TargetID: "dev"}, {ID: "sit", Kind: "deploy", TargetID: "shared"}}},
			}},
	}
}

func TestOwnership(t *testing.T) {
	x := sample()
	if err := x.resolve(); err != nil || x.StageID != "sit" {
		t.Fatal(x, err)
	}
	x = sample()
	x.topology.Lines[1].Stages = append(x.topology.Lines[1].Stages, domain.DeploymentStage{ID: "second", Kind: "deploy", TargetID: "shared"})
	if !errors.Is(x.resolve(), ErrAmbiguous) {
		t.Fatal("ambiguous target")
	}
	x = sample()
	x.publication = true
	x.topology.Lines[1].Stages[1].Kind = "release"
	if !errors.Is(x.resolve(), ErrAmbiguous) {
		t.Fatal("missing batch")
	}
	x.batchLine, x.batchStage, x.formal = "normal", "dev", "sit"
	if err := x.resolve(); err != nil || x.StageID != "sit" {
		t.Fatal(err)
	}
	// 原始組版只能屬於建立它的階段，不能算到使用同一目標的下一階段。
	x = sample()
	x.candidate = x.SourceRunID
	if !errors.Is(x.resolve(), ErrAmbiguous) {
		t.Fatal("original run moved to another stage")
	}
	x = sample()
	x.owners = 2
	if x.resolve() == nil {
		t.Fatal("ambiguous pipeline")
	}
	x.sharedCandidate = true
	if x.resolve() != nil || x.ownsCI() {
		t.Fatal("child owns shared CI")
	}
	x.SourceRunID = x.candidate
	if !x.ownsCI() {
		t.Fatal("missing original CI")
	}
}

func TestDeployment(t *testing.T) {
	x := sample()
	now := time.Now()
	x.status = "ci_failed"
	x.finished = &now
	if e, err := x.deploymentEvent(); err != nil || e.Kind != "" {
		t.Fatal(e, err)
	}
	x.status = "deployment_failed"
	if e, err := x.deploymentEvent(); err != nil || e.Kind != "deployment.failed" || e.At != now {
		t.Fatal(e, err)
	}
	x.status, x.deployment = "succeeded", "9"
	x.proof = &domain.DeploymentEvidence{DeploymentID: "9", Environment: "SIT", ArtifactID: "digest", SHA: x.SHA, DeployedAt: now, Pipeline: domain.Pipeline{ID: "8"}}
	if e, err := x.deploymentEvent(); err != nil || e.Kind != "deployment.succeeded" || e.Key == "" {
		t.Fatal(e, err)
	}
	x.proof.SHA = "wrong"
	if _, err := x.deploymentEvent(); err == nil {
		t.Fatal("wrong SHA")
	}
}

func TestGitLab(t *testing.T) {
	x := sample()
	if err := x.resolve(); err != nil {
		t.Fatal(err)
	}
	p := fmt.Sprintf(`{"id":8,"project_id":12,"ref":"test","sha":"%s","status":"canceled","finished_at":"2026-12-01T00:00:00Z"}`, x.SHA)
	j := fmt.Sprintf(`{"id":7,"name":"package","status":"success","commit":{"id":"%s"},"pipeline":%s}`, x.SHA, p)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("PRIVATE-TOKEN") != "secret" {
			t.Error("unexpected request")
		}
		switch r.URL.Path {
		case "/pipelines/8":
			fmt.Fprint(w, p)
		case "/pipelines/8/jobs":
			if r.URL.Query().Get("include_retried") != "true" {
				t.Error("missing retries")
			}
			if r.URL.Query().Get("page") == "1" {
				w.Header().Set("X-Next-Page", "2")
			}
			fmt.Fprintf(w, "[%s]", j)
		case "/jobs/7/artifacts/out/app.jar":
			fmt.Fprint(w, "artifact")
		case "/repository/tree":
			if r.URL.Query().Get("ref") != x.SHA {
				t.Error("mutable source")
			}
			fmt.Fprint(w, `[{"id":"ce013625030ba8dba906f756967f9e9ca394464a","type":"blob","mode":"100644","path":"src/file"}]`)
		case "/repository/blobs/ce013625030ba8dba906f756967f9e9ca394464a/raw":
			fmt.Fprintln(w, "hello")
		case "/redirect":
			http.Redirect(w, r, "/pipelines/8", 302)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := project{srv.URL, "secret"}
	e, err := g.pipeline(t.Context(), x)
	if err != nil || e.Kind != "pipeline.canceled" || e.StageID != "dev" || e.At.IsZero() {
		t.Fatal(e, err)
	}
	if _, err = g.finalJob(t.Context(), x, "package"); err == nil {
		t.Fatal("duplicate job")
	}
	single := job{ID: "7"}
	artifact, err := g.artifact(t.Context(), single, "out/app.jar", 32)
	if err != nil || string(artifact) != "artifact" {
		t.Fatal(err)
	}
	expired := time.Now().Add(-time.Hour)
	single.Expires = &expired
	if _, err = g.artifact(t.Context(), single, "out/app.jar", 32); err == nil {
		t.Fatal("expired artifact")
	}
	if _, _, err = g.get(t.Context(), "/redirect", 1024); err == nil {
		t.Fatal("followed redirect")
	}
	dir := t.TempDir()
	if err = populate(dir, "source", func(root *os.Root) error { return g.source(t.Context(), x.SHA, root) }); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "source/src/file"))
	if err != nil || string(data) != "hello\n" {
		t.Fatal(err)
	}
	x.SHA = strings.Repeat("b", 40)
	if _, err = g.pipeline(t.Context(), x); err == nil {
		t.Fatal("wrong SHA")
	}
}

func TestFiles(t *testing.T) {
	for _, s := range []string{"../escape", "/escape", "a/../b", ".GiT/config", "a\\b", "."} {
		if safe(s) {
			t.Fatal(s)
		}
	}
	dir := t.TempDir()
	b := []byte("ok")
	if err := os.WriteFile(filepath.Join(dir, "obj"), b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readObject(dir, "obj", 2, fmt.Sprintf("%x", sha256.Sum256(b))); err != nil {
		t.Fatal(err)
	}
	if _, err := readObject(dir, "obj", 2, "wrong"); err == nil {
		t.Fatal("corrupt object")
	}
	if err := populate(dir, "artifacts", func(root *os.Root) error { return write(root, "../bad", b, 0444) }); err == nil {
		t.Fatal("escape")
	}
	if _, err := os.Stat(filepath.Join(dir, "artifacts")); !os.IsNotExist(err) {
		t.Fatal("partial output")
	}
}

func TestPopulateRollbackAndRetry(t *testing.T) {
	dir := t.TempDir()
	fill := func(root *os.Root) error { return write(root, "nested/file", []byte("ok"), 0444) }
	err := populate(dir, "source", func(root *os.Root) error {
		if err := fill(root); err != nil {
			return err
		}
		return write(root, ".Git/config", nil, 0444)
	})
	if !errors.Is(err, ErrEvidence) {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, "source")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial source", err)
	}
	if err = populate(dir, "source", fill); err != nil {
		t.Fatal(err)
	}
	if err = populate(dir, "source", fill); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "source/nested/file")); err != nil || string(data) != "ok" {
		t.Fatal(data, err)
	}
}
