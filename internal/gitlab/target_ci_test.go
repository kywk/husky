package gitlab

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"husky/internal/domain"
	"husky/internal/provider"
)

func TestCC07GitLabPinsJobAndRecoversLostDispatch(t *testing.T) {
	jobName := "deploy: staging"
	const target = "staging/canary"
	digest := strings.Repeat("ab", 32)
	request := provider.DeploymentRequest{
		OperationID: "cc07-op", RunID: "cc07-run", CandidateRef: "refs/heads/preview/cc07",
		CandidateSHA: sha, Environment: target, TargetEnvironment: target, ArtifactID: "sha256:" + digest,
		TargetConfig: &domain.TargetConfig{TargetID: "staging", Environment: target,
			ConfigurationRevision: 7, SuccessRef: "refs/heads/deploy/canary",
			CI: domain.TargetCI{TriggerMode: domain.TriggerManual, DeploymentJob: &jobName, ArtifactPaths: []string{"dist/app"}}},
	}
	var sent []variable
	var posts, evidenceReads int
	pipelineStatus, deployJob, startedJob := "success", "deploy: other", ""
	pipeline := func() string {
		return fmt.Sprintf(`{"id":12,"project_id":17,"name":"husky:cc07-op","source":"api","ref":"preview/cc07",
			"sha":%q,"status":%q,"web_url":"https://gitlab.example/pipelines/12","created_at":"2026-12-03T03:00:00Z"}`, sha, pipelineStatus)
	}
	client := testClient(t, func(r *http.Request) (int, http.Header, string) {
		switch strings.TrimPrefix(r.URL.EscapedPath(), "/gitlab/api/v4/projects/17") {
		case "/pipelines":
			if sent == nil {
				return 200, nil, `[]`
			}
			return 200, nil, `[` + pipeline() + `]`
		case "/repository/branches/preview%2Fcc07":
			return 200, nil, fmt.Sprintf(`{"name":"preview/cc07","commit":{"id":%q}}`, sha)
		case "/pipeline":
			posts++
			var body struct {
				Ref       string
				Variables []variable
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Ref != request.CandidateRef {
				t.Fatalf("invalid pipeline request: %s %v", body.Ref, err)
			}
			sent = body.Variables
			return 503, nil, `{"message":"response lost"}`
		case "/pipelines/12/variables":
			wire, err := json.Marshal(sent)
			if err != nil {
				t.Fatal(err)
			}
			return 200, nil, string(wire)
		case "/deployments":
			if r.URL.Query().Get("environment") != target {
				t.Fatal("query used a different physical target")
			}
			if deployJob == "" {
				return 200, nil, `[]`
			}
			return 200, nil, fmt.Sprintf(`[{"id":42,"ref":"preview/cc07","sha":%q,"status":"success",
				"environment":{"name":%q},"deployable":{"id":32,"name":%q,"status":"success",
				"finished_at":"2026-12-03T03:01:00Z","pipeline":{"id":12,"sha":%q}}}]`, sha, target, deployJob, sha)
		case "/pipelines/12/jobs":
			if r.URL.Query().Get("include_retried") != "true" {
				t.Fatal("job lookup omitted retried attempts")
			}
			return 200, nil, fmt.Sprintf(`[{"name":"unrelated","stage":"deploy","started_at":"2026-12-03T03:00:10Z"},
				{"name":%q,"stage":"verification","started_at":"2026-12-03T03:00:11Z"}]`, startedJob)
		case "/jobs/32/artifacts/husky-deployment.json":
			evidenceReads++
			return 200, nil, fmt.Sprintf(`{"operation_id":"cc07-op","run_id":"cc07-run","candidate_sha":%q,
				"environment":%q,"artifact_id":%q,"artifact_sha256":%q}`, sha, target, request.ArtifactID, digest)
		}
		t.Fatalf("unexpected GitLab request %s", r.URL)
		return 500, nil, ""
	})

	ledger := &guard{}
	ci := NewCI(client, ledger)
	if _, err := ci.StartDeployment(t.Context(), repo, request); err == nil || posts != 1 {
		t.Fatalf("expected lost dispatch response, posts=%d, err=%v", posts, err)
	}
	values := make(map[string]string, len(sent))
	for _, item := range sent {
		values[item.Key] = item.Value
	}
	var config domain.TargetConfig
	if err := json.Unmarshal([]byte(values[targetConfigVariable]), &config); err != nil ||
		!request.TargetConfig.Equal(&config) || values[deploymentJobVariable] != jobName {
		t.Fatalf("pipeline did not receive the full config: %+v, error=%v", config, err)
	}
	ci = NewCI(client, ledger)
	if link, err := ci.StartDeployment(t.Context(), repo, request); err != nil || link.ID != "12" || posts != 1 {
		t.Fatalf("dispatch recovery made another POST: posts=%d link=%+v err=%v", posts, link, err)
	}
	checkStatus := func(want domain.DeploymentStatus) domain.DeploymentAttempt {
		t.Helper()
		attempt, found, err := ci.LookupDeployment(t.Context(), repo, request.OperationID)
		if err != nil || !found || attempt.Status != want {
			t.Fatalf("deployment lookup = %+v, found=%t, err=%v, want %s", attempt, found, err, want)
		}
		return attempt
	}
	checkStatus(domain.DeploymentUnknown)
	if evidenceReads != 0 {
		t.Fatal("deployment evidence was read from a different job")
	}
	pipelineStatus, deployJob, startedJob = "failed", "", "unrelated-test"
	checkStatus(domain.DeploymentCIFailed)
	startedJob = jobName
	checkStatus(domain.DeploymentUnknown)
	pipelineStatus, deployJob = "success", jobName
	if result := checkStatus(domain.DeploymentSucceeded); result.Evidence == nil || result.Evidence.ArtifactID != request.ArtifactID {
		t.Fatalf("matching job's evidence was lost: %+v", result)
	}
}
