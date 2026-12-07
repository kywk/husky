package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"husky/internal/artifacts"
	"husky/internal/domain"
	"husky/internal/provider"
)

// 本檔以 testdata/contract 的完整回應驗證 adapter 讀到的欄位。fixtures 為手寫，未經實機錄製。

const contractBase = "/gitlab/api/v4"

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/contract/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

type contractReply struct {
	status int
	name   string
}

// contractClient 依「方法 路徑」回放 fixtures，未列出的請求視為測試失敗。
func contractClient(t *testing.T, routes map[string]contractReply) *Client {
	t.Helper()
	return testClient(t, func(r *http.Request) (int, http.Header, string) {
		key := r.Method + " " + strings.TrimPrefix(r.URL.EscapedPath(), contractBase)
		reply, found := routes[key]
		if !found {
			t.Fatalf("unexpected request %s", key)
		}
		return reply.status, http.Header{}, fixture(t, reply.name)
	})
}

func ok(name string) contractReply { return contractReply{http.StatusOK, name} }

func TestContractRepository(t *testing.T) {
	c := contractClient(t, map[string]contractReply{
		"GET /projects/17":                                           ok("project"),
		"GET /projects/17/repository/branches":                       ok("branches"),
		"GET /projects/17/repository/branches/husky%2Fpreview%2Fuat": ok("branch"),
		"GET /projects/17/repository/branches/gone":                  {http.StatusNotFound, "branch_not_found"},
		"GET /projects/17/merge_requests":                            ok("merge_requests"),
	})
	ctx := context.Background()
	repository, err := c.GetRepository(ctx, repo)
	if err != nil || repository.Path != "group/service" {
		t.Fatalf("repository: %+v, %v", repository, err)
	}
	page, err := c.ListBranches(ctx, repo, "")
	if err != nil || len(page.Branches) != 1 || page.Branches[0] != (provider.Branch{Ref: "refs/heads/ticket/PAY-42", SHA: sha}) {
		t.Fatalf("branches: %+v, %v", page, err)
	}
	if got, found, err := c.LookupRef(ctx, repo, "refs/heads/husky/preview/uat"); err != nil || !found || got != sha {
		t.Fatalf("ref: %s %v %v", got, found, err)
	}
	if _, found, err := c.LookupRef(ctx, repo, "refs/heads/gone"); err != nil || found {
		t.Fatalf("missing ref: %v %v", found, err)
	}
	requests, err := c.ListIncomingMergeRequests(ctx, repository, "refs/heads/ticket/PAY-42")
	if err != nil || len(requests) != 1 {
		t.Fatalf("merge requests: %+v, %v", requests, err)
	}
	if got := requests[0]; got.ID != "300" || got.IID != "4" || got.State != "opened" || got.URL == "" ||
		got.UpdatedAt.IsZero() || got.Source.BranchRef != "refs/heads/fix/PAY-42" {
		t.Fatalf("merge request: %+v", got)
	}
}

func TestContractProjectCatalog(t *testing.T) {
	c := contractClient(t, map[string]contractReply{
		"GET /projects":              ok("projects"),
		"GET /groups/group/projects": ok("projects"),
		"GET /projects/17":           ok("project"),
		"GET /groups/group":          ok("group"),
	})
	ctx := context.Background()
	scope := provider.ProjectScope{BaseURL: "https://gitlab.example/gitlab", AccessToken: "test-token"}
	want := provider.Project{ID: "17", Name: "service", Path: "group/service", DefaultBranch: "main", Visibility: "private"}
	for _, group := range []string{"", "group"} {
		scope.GroupIdentifier = group
		projects, next, err := c.ListProjects(ctx, scope, "", "")
		if err != nil || next != "" || len(projects) != 2 || projects[0] != want {
			t.Fatalf("projects in %q: %+v %q %v", group, projects, next, err)
		}
	}
	if got, err := c.ProjectInScope(ctx, scope, "17"); err != nil || got != want {
		t.Fatalf("project in scope: %+v %v", got, err)
	}
}

func contractRequest() provider.DeploymentRequest {
	return provider.DeploymentRequest{
		OperationID: "op-fixture-1", RunID: "run-fixture-1", CandidateSHA: sha,
		CandidateRef: "refs/heads/husky/preview/uat", Environment: domain.EnvUAT,
	}
}

func TestContractDispatch(t *testing.T) {
	routes := map[string]contractReply{
		"GET /projects/17/pipelines":                                 ok("empty_list"),
		"GET /projects/17/repository/branches/husky%2Fpreview%2Fuat": ok("branch"),
		"POST /projects/17/pipeline":                                 {http.StatusCreated, "pipeline_created"},
	}
	ctx := context.Background()
	started, err := NewCI(contractClient(t, routes), &guard{}).StartDeployment(ctx, repo, contractRequest())
	if err != nil || started.ID != "501" || started.URL == "" {
		t.Fatalf("pipeline: %+v %v", started, err)
	}
	routes["POST /projects/17/pipeline"] = contractReply{http.StatusBadRequest, "pipeline_rejected"}
	_, err = NewCI(contractClient(t, routes), &guard{}).StartDeployment(ctx, repo, contractRequest())
	if !errors.Is(err, provider.DispatchRejectedByJobRules) {
		t.Fatalf("rejection: %v", err)
	}
}

func TestContractDeploymentEvidence(t *testing.T) {
	c := contractClient(t, map[string]contractReply{
		"GET /projects/17/pipelines":                                ok("pipelines"),
		"GET /projects/17/pipelines/501":                            ok("pipeline"),
		"GET /projects/17/pipelines/501/variables":                  ok("pipeline_variables"),
		"GET /projects/17/deployments":                              ok("deployments"),
		"GET /projects/17/environments":                             ok("environments"),
		"GET /projects/17/jobs/901/artifacts/husky-deployment.json": ok("deployment_evidence"),
	})
	ci := NewCI(c, &guard{request: contractRequest()})
	ctx := context.Background()
	attempt, found, err := ci.LookupDeployment(ctx, repo, "op-fixture-1")
	if err != nil || !found || attempt.Status != domain.DeploymentSucceeded || attempt.DeploymentID != "701" ||
		attempt.StartedAt.IsZero() || attempt.FinishedAt == nil || attempt.Evidence == nil {
		t.Fatalf("attempt: %+v %v %v", attempt, found, err)
	}
	observed, err := ci.ObserveEnvironment(ctx, repo, domain.EnvUAT)
	if err != nil || observed == nil || observed.SHA != sha || observed.Environment != domain.EnvUAT ||
		observed.Pipeline.ID != "501" || !strings.HasPrefix(observed.ArtifactID, "sha256:") {
		t.Fatalf("observed: %+v %v", observed, err)
	}
}

func TestContractPipelineEndedBeforeDeployment(t *testing.T) {
	c := contractClient(t, map[string]contractReply{
		"GET /projects/17/pipelines":               ok("pipelines"),
		"GET /projects/17/pipelines/501/variables": ok("pipeline_variables"),
		"GET /projects/17/pipelines/501/jobs":      ok("jobs_unstarted"),
		"GET /projects/17/deployments":             ok("empty_list"),
	})
	attempt, found, err := NewCI(c, &guard{request: contractRequest()}).LookupDeployment(context.Background(), repo, "op-fixture-1")
	if err != nil || !found || attempt.Status != domain.DeploymentCIFailed {
		t.Fatalf("attempt: %+v %v %v", attempt, found, err)
	}
}

func TestContractRunnerJob(t *testing.T) {
	runner := NewArtifactRunner(contractClient(t, map[string]contractReply{"GET /projects/17/jobs/901": ok("job")}))
	// job 回應的 pipeline 物件含 project_id，adapter 以此確認歸屬。
	matched, err := runner.MatchesJob(context.Background(), repo, "https://gitlab.example/gitlab", artifacts.JobIdentity{
		ProjectID: "17", PipelineID: "501", JobID: "901", Ref: "refs/heads/husky/preview/uat", SHA: sha, Environment: "REG",
	}, "deploy")
	if err != nil || !matched {
		t.Fatalf("job: %v %v", matched, err)
	}
}

func TestContractWebhooks(t *testing.T) {
	c := testClient(t, nil)
	for _, tt := range []struct {
		name, header string
		want         provider.Event
	}{
		{"webhook_push", "Push Hook", provider.Event{ID: "delivery", Repository: repo, Kind: provider.EventBranchPush, Ref: "refs/heads/ticket/PAY-42"}},
		{"webhook_pipeline", "Pipeline Hook", provider.Event{ID: "delivery", Repository: repo, Kind: provider.EventCI, PipelineID: "501"}},
	} {
		body := []byte(fixture(t, tt.name))
		if !json.Valid(body) {
			t.Fatalf("invalid fixture %s", tt.name)
		}
		headers := http.Header{}
		headers.Set("X-Gitlab-Event", tt.header)
		headers.Set("X-Gitlab-Token", "test-secret")
		headers.Set("Webhook-Id", "delivery")
		event, err := c.VerifyAndParse(context.Background(), "test-connection", headers, body)
		if err != nil || event != tt.want {
			t.Fatalf("%s: %+v %v", tt.name, event, err)
		}
	}
}
