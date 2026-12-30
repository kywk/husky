package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
)

var repo = domain.RepositoryID{Provider: "gitlab", Instance: "self-managed", ProjectID: "17"}

const sha = "1234567890abcdef1234567890abcdef12345678"

// A migrated board can still map the logical UAT environment to the original target.
const legacyUATTarget = "REG"

type responder func(*http.Request) (int, http.Header, string)

func (respond responder) RoundTrip(r *http.Request) (*http.Response, error) {
	status, header, body := respond(r)
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func testClient(t *testing.T, handle responder) *Client {
	t.Helper()
	return New(&http.Client{Transport: responder(func(request *http.Request) (int, http.Header, string) {
		if request.URL.Host != "gitlab.example" || request.Header.Get("PRIVATE-TOKEN") != "test-token" {
			t.Fatalf("invalid GitLab target or authorization: %s", request.URL)
		}
		return handle(request)
	})}, func(context.Context, domain.RepositoryID) (Connection, error) {
		return Connection{BaseURL: "https://gitlab.example/gitlab", AccessToken: "test-token", Environments: map[domain.Environment]string{domain.EnvUAT: legacyUATTarget}}, nil
	}, func(_ context.Context, connection, project string) (WebhookBinding, error) {
		if connection != "test-connection" || project != repo.ProjectID {
			return WebhookBinding{}, ErrWebhookUnauthorized
		}
		return WebhookBinding{Repository: repo, Secret: "test-secret"}, nil
	})
}

func TestRepositoryPaginationAndVerifiedAbsence(t *testing.T) {
	c := testClient(t, func(r *http.Request) (int, http.Header, string) {
		switch r.URL.EscapedPath() {
		case "/gitlab/api/v4/projects/17":
			return 200, nil, `{"id":17,"path_with_namespace":"group/renamed"}`
		case "/gitlab/api/v4/projects/17/repository/branches":
			if r.URL.Query().Get("page") == "1" {
				return 200, http.Header{"Link": {`<https://gitlab.example/gitlab/api/v4/projects/17/repository/branches?page=2>; rel="next"`}},
					fmt.Sprintf(`[{"name":"ticket/PAY-42","commit":{"id":%q}}]`, sha)
			}
			return 503, nil, `{"message":"Unavailable"}`
		case "/gitlab/api/v4/projects/17/repository/branches/ticket%2Fmissing":
			return 404, nil, `{"message":"404 Branch Not Found"}`
		case "/gitlab/api/v4/projects/17/repository/branches/ticket%2Fpermission":
			return 404, nil, `{"message":"404 Project Not Found"}`
		}
		t.Fatalf("unexpected request %s", r.URL)
		return 500, nil, ""
	})
	ctx := context.Background()
	metadata, err := c.GetRepository(ctx, repo)
	if err != nil || metadata.RepositoryID != repo || metadata.Path != "group/renamed" {
		t.Fatalf("metadata: %+v, error: %v", metadata, err)
	}
	page, err := c.ListBranches(ctx, repo, "")
	if err != nil || page.NextCursor != "2" || len(page.Branches) != 1 || page.Branches[0] != (provider.Branch{Ref: "refs/heads/ticket/PAY-42", SHA: sha}) {
		t.Fatalf("page: %+v, error: %v", page, err)
	}
	if _, err := c.ListBranches(ctx, repo, page.NextCursor); err == nil {
		t.Fatal("partial response was mistaken for a complete branch list")
	}
	if _, found, err := c.LookupRef(ctx, repo, "refs/heads/ticket/missing"); found || err != nil {
		t.Fatalf("verified missing ref: found=%v, error=%v", found, err)
	}
	if _, found, err := c.LookupRef(ctx, repo, "refs/heads/ticket/permission"); found || err == nil {
		t.Fatalf("permission error was treated as missing: found=%v, error=%v", found, err)
	}
}

func TestWebhookVerification(t *testing.T) {
	c := testClient(t, nil)
	headers := make(http.Header)
	headers.Set("X-Gitlab-Event", "Push Hook")
	headers.Set("X-Gitlab-Token", "test-secret")
	headers.Set("Webhook-Id", "delivery")
	body := []byte(`{"object_kind":"push","project_id":17,"ref":"refs/heads/ticket/PAY-42","after":"0000000000000000000000000000000000000000"}`)
	ctx := context.Background()
	event, err := c.VerifyAndParse(ctx, "test-connection", headers, body)
	if err != nil || event != (provider.Event{ID: "delivery", Repository: repo, Ref: "refs/heads/ticket/PAY-42", Kind: provider.EventBranchPush}) {
		t.Fatalf("event: %+v, error: %v", event, err)
	}
	cases := []struct {
		name, body, token string
		err               error
	}{
		{"bad token", string(body), "wrong", ErrWebhookUnauthorized},
		{"wrong project", strings.Replace(string(body), "17", "18", 1), "test-secret", ErrWebhookUnauthorized},
		{"project conflict", `{"object_kind":"push","project_id":17,"project":{"id":18}}`, "test-secret", ErrWebhookInvalid},
		{"managed ref", strings.Replace(string(body), "ticket/PAY-42", "husky/dev", 1), "test-secret", ErrWebhookIgnored},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			headers.Set("X-Gitlab-Token", tt.token)
			if _, err := c.VerifyAndParse(ctx, "test-connection", headers, []byte(tt.body)); !errors.Is(err, tt.err) {
				t.Fatalf("got %v, want %v", err, tt.err)
			}
		})
	}
	headers.Set("X-Gitlab-Event", "Pipeline Hook")
	event, err = c.VerifyAndParse(ctx, "test-connection", headers, []byte(`{"object_kind":"pipeline","project":{"id":17},"object_attributes":{"id":553}}`))
	if err != nil || event.Kind != provider.EventCI || event.PipelineID != "553" {
		t.Fatalf("pipeline event: %+v, error: %v", event, err)
	}
}

func TestWebhookDeliveryIDAndProjectFields(t *testing.T) {
	c := testClient(t, nil)
	parse := func(body, header, id string) (provider.Event, error) {
		headers := http.Header{"X-Gitlab-Event": {"Pipeline Hook"}, "X-Gitlab-Token": {"test-secret"}}
		if header != "" {
			headers.Set(header, id)
		}
		return c.VerifyAndParse(t.Context(), "test-connection", headers, []byte(body))
	}
	const body = `{"object_kind":"pipeline","object_attributes":{"id":553,"project_id":17}}`
	for header, want := range map[string]string{"Idempotency-Key": "key", "X-Gitlab-Webhook-UUID": "uuid"} {
		if event, err := parse(body, header, want); err != nil || event.ID != want {
			t.Errorf("%s: %+v %v", header, event, err)
		}
	}
	// 缺少識別碼時以內容雜湊去重：同內容相同、不同內容相異。
	first, err := parse(body, "", "")
	again, _ := parse(body, "", "")
	other, _ := parse(strings.Replace(body, "553", "554", 1), "", "")
	if err != nil || !strings.HasPrefix(first.ID, "sha256:") || first.ID != again.ID || first.ID == other.ID {
		t.Fatalf("digest IDs: %q %q %q %v", first.ID, again.ID, other.ID, err)
	}
	if _, err := parse(body, "Webhook-Id", strings.Repeat("a", 257)); !errors.Is(err, ErrWebhookInvalid) {
		t.Errorf("過長識別碼: %v", err)
	}
	if _, err := parse(`{"object_kind":"pipeline","object_attributes":{"id":553}}`, "", ""); !errors.Is(err, ErrWebhookInvalid) {
		t.Errorf("缺少專案: %v", err)
	}
	if _, err := parse(strings.Replace(body, "17", "-17", 1), "", ""); !errors.Is(err, ErrWebhookInvalid) {
		t.Errorf("負數專案: %v", err)
	}
}

type guard struct {
	request   provider.DeploymentRequest
	rejection provider.DispatchRejection
	writeErr  error
}

func (g *guard) ClaimDispatch(_ context.Context, _ domain.RepositoryID, request provider.DeploymentRequest) (bool, error) {
	if g.request == request {
		return false, nil
	}
	if g.request.OperationID != "" {
		return false, errors.New("unexpected operation")
	}
	g.request = request
	return true, nil
}

func (g *guard) ClaimedDispatch(_ context.Context, _ domain.RepositoryID, id string) (provider.DispatchClaim, bool, error) {
	if g.request.OperationID != id {
		return provider.DispatchClaim{}, false, nil
	}
	return provider.DispatchClaim{Request: g.request, Rejection: g.rejection}, true, nil
}

func (g *guard) RecordDispatchRejection(_ context.Context, _ domain.RepositoryID, id string, rejection provider.DispatchRejection) (bool, error) {
	if g.writeErr != nil || g.request.OperationID != id || g.rejection != "" {
		return false, g.writeErr
	}
	g.rejection = rejection
	return true, nil
}

func TestDeploymentDispatchRejectionRequiresDurableGitLabValidation(t *testing.T) {
	const workflowRejected = `{"message":{"base":["Pipeline filtered out by workflow rules."]}}`
	const qaWorkflowMessage = "The pipeline did not run. Review the workflow:rules configuration for the pipeline."
	const qaWorkflowRejected = `{"message":{"base":["` + qaWorkflowMessage + `"]}}`
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		writeErr error
		want     provider.DispatchRejection
	}{
		{"workflow validation", 400, workflowRejected, nil, provider.DispatchRejectedByWorkflow},
		{"workflow validation in QA", 400, qaWorkflowRejected, nil, provider.DispatchRejectedByWorkflow},
		{"jobs validation", 400, `{"message":{"base":["The resulting pipeline would have been empty. Review the rules configuration for the relevant jobs."]}}`, nil, provider.DispatchRejectedByJobRules},
		{"reference unavailable", 400, `{"message":{"base":["Reference not found"]}}`, nil, ""},
		{"unrecognized base error", 400, `{"message":{"base":["Undefined error"]}}`, nil, ""},
		{"generic HTTP error", 400, `{"message":"Bad Request"}`, nil, ""},
		{"wrong HTTP status", 503, qaWorkflowRejected, nil, ""},
		{"workflow text outside base", 400, `{"message":{"ref":["` + qaWorkflowMessage + `"]}}`, nil, ""},
		{"workflow prefix with extra text", 400, `{"message":{"base":["` + qaWorkflowMessage + ` Additional details."]}}`, nil, ""},
		{"mixed errors", 400, `{"message":{"base":["` + qaWorkflowMessage + `","Undefined error"]}}`, nil, ""},
		{"incomplete response", 400, workflowRejected[:len(workflowRejected)-1], nil, ""},
		{"failed guard write", 400, qaWorkflowRejected, errors.New("database unavailable"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := provider.DeploymentRequest{OperationID: "op-reject", RunID: "run-1",
				CandidateRef: "refs/heads/preview/production/p1", CandidateSHA: sha, Environment: domain.EnvPROD}
			posts := 0
			client := testClient(t, func(r *http.Request) (int, http.Header, string) {
				switch strings.TrimPrefix(r.URL.EscapedPath(), "/gitlab/api/v4/projects/17") {
				case "/pipelines":
					return 200, nil, `[]`
				case "/repository/branches/preview%2Fproduction%2Fp1":
					return 200, nil, fmt.Sprintf(`{"name":"preview/production/p1","commit":{"id":%q}}`, sha)
				case "/pipeline":
					posts++
					return tc.status, nil, tc.body
				}
				t.Fatalf("unexpected GitLab request %s", r.URL)
				return 500, nil, ""
			})
			ledger := &guard{writeErr: tc.writeErr}
			for range 2 {
				_, err := NewCI(client, ledger).StartDeployment(t.Context(), repo, request)
				if tc.want.Valid() && !errors.Is(err, tc.want) || !tc.want.Valid() && !errors.Is(err, ErrDispatchUncertain) {
					t.Fatalf("dispatch error = %v, rejection = %q", err, string(tc.want))
				}
			}
			attempt, found, err := NewCI(client, ledger).LookupDeployment(t.Context(), repo, request.OperationID)
			if tc.want.Valid() {
				if found || !errors.Is(err, tc.want) {
					t.Fatalf("lookup did not replay the saved rejection: %+v, %v, %v", attempt, found, err)
				}
			} else if err != nil || !found || attempt.Status != domain.DeploymentUnknown {
				t.Fatalf("lookup did not preserve uncertainty: %+v, %v, %v", attempt, found, err)
			}
			if posts != 1 || ledger.rejection != tc.want {
				t.Fatalf("POSTs = %d, saved rejection = %q", posts, string(ledger.rejection))
			}
		})
	}
}

func TestDeploymentDispatchSurvivesLostResponse(t *testing.T) {
	posts := 0
	request := provider.DeploymentRequest{OperationID: "op-1", RunID: "run-1", CandidateRef: "refs/heads/preview/release/v1/1", CandidateSHA: sha, Environment: domain.EnvUAT}
	c := testClient(t, func(r *http.Request) (int, http.Header, string) {
		switch strings.TrimPrefix(r.URL.EscapedPath(), "/gitlab/api/v4/projects/17") {
		case "/pipelines":
			if r.URL.Query().Get("name") != "husky:op-1" || r.URL.Query().Get("source") != "api" {
				t.Fatalf("pipeline lookup was not limited to the operation")
			}
			return 200, nil, `[]`
		case "/repository/branches/preview%2Frelease%2Fv1%2F1":
			return 200, nil, fmt.Sprintf(`{"name":"preview/release/v1/1","commit":{"id":%q}}`, sha)
		case "/pipeline":
			posts++
			var wire struct {
				Ref       string
				Variables []variable
			}
			if err := json.NewDecoder(r.Body).Decode(&wire); err != nil || wire.Ref != request.CandidateRef || len(wire.Variables) != 4 || wire.Variables[3] != (variable{environmentVar, legacyUATTarget}) {
				t.Fatalf("wire request: %+v, error: %v", wire, err)
			}
			return 503, nil, `{"message":"Unavailable"}`
		}
		t.Fatalf("unexpected request %s", r.URL)
		return 500, nil, ""
	})
	ctx := context.Background()
	g := &guard{}
	for range 2 {
		if _, err := NewCI(c, g).StartDeployment(ctx, repo, request); !errors.Is(err, ErrDispatchUncertain) {
			t.Fatalf("expected dispatch uncertainty, got %v", err)
		}
	}
	if posts != 1 {
		t.Fatalf("external POST count = %d, want 1", posts)
	}
	attempt, found, err := NewCI(c, g).LookupDeployment(ctx, repo, request.OperationID)
	if err != nil || !found || attempt.Status != domain.DeploymentUnknown {
		t.Fatalf("after uncertain POST: %+v, found=%v, error=%v", attempt, found, err)
	}
}

func TestConfiguredTargetUsesPinnedGitLabEnvironment(t *testing.T) {
	const target = "slot/uat-internal"
	digest := "sha256:" + strings.Repeat("ab", 32)
	request := provider.DeploymentRequest{OperationID: "op-line", RunID: "run-line", CandidateRef: "refs/heads/preview/lines/run-line",
		CandidateSHA: sha, Environment: domain.Environment(target), TargetEnvironment: target, ArtifactID: digest}
	var sent []variable
	const pipeline = `{"id":12,"project_id":17,"name":"husky:op-line","source":"api","ref":"preview/lines/run-line",` +
		`"sha":"` + sha + `","status":"running","web_url":"https://gitlab.example/pipelines/12","created_at":"2026-11-29T01:30:00Z"}`
	client := testClient(t, func(r *http.Request) (int, http.Header, string) {
		switch strings.TrimPrefix(r.URL.EscapedPath(), "/gitlab/api/v4/projects/17") {
		case "/pipelines":
			if sent == nil {
				return 200, nil, `[]`
			}
			return 200, nil, `[` + pipeline + `]`
		case "/repository/branches/preview%2Flines%2Frun-line":
			return 200, nil, fmt.Sprintf(`{"name":"preview/lines/run-line","commit":{"id":%q}}`, sha)
		case "/pipeline":
			var body struct {
				Ref       string
				Variables []variable
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.Ref != request.CandidateRef {
				return 400, nil, `{"message":{"base":["Reference not found"]}}`
			}
			sent = body.Variables
			return 201, nil, pipeline
		case "/pipelines/12/variables":
			wire, err := json.Marshal(sent)
			if err != nil {
				t.Fatal(err)
			}
			return 200, nil, string(wire)
		case "/deployments":
			if got := r.URL.Query().Get("environment"); got != target {
				t.Fatalf("queried target %q, want %q", got, target)
			}
			return 200, nil, `[]`
		}
		t.Fatalf("unexpected GitLab request %s", r.URL)
		return 500, nil, ""
	})
	ledger := &guard{}
	ci := NewCI(client, ledger)
	link, err := ci.StartDeployment(t.Context(), repo, request)
	if err != nil || link.ID != "12" || len(sent) != 6 || sent[3] != (variable{environmentVar, target}) ||
		sent[4] != (variable{logicalVariable, target}) || sent[5] != (variable{artifactVariable, digest}) {
		t.Fatalf("configured dispatch: link=%+v variables=%+v error=%v", link, sent, err)
	}
	attempt, found, err := ci.LookupDeployment(t.Context(), repo, request.OperationID)
	if err != nil || !found || attempt.Status != domain.DeploymentPending {
		t.Fatalf("configured lookup: %+v found=%v error=%v", attempt, found, err)
	}
	unknown, found, err := NewCI(client, &guard{}).LookupDeployment(t.Context(), repo, request.OperationID)
	if err != nil || !found || unknown.Status != domain.DeploymentUnknown {
		t.Fatalf("unclaimed lookup: %+v found=%v error=%v", unknown, found, err)
	}
}

const skippedDeployJobs = `[{"id":8,"stage":"deploy","status":"skipped","started_at":null},{"id":9,"stage":"deploy","status":"skipped","started_at":null}]`

const skippedWithStartedRetry = `[{"id":8,"stage":"deploy","status":"skipped","started_at":null},{"id":6,"stage":"deploy","status":"failed","started_at":"2026-11-29T01:30:40Z"}]`

func TestLookupChecksDeploymentAndArtifact(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	for _, tt := range []struct {
		name, pipelineStatus, deploymentStatus, artifactEnvironment, jobs string
		want                                                              domain.DeploymentStatus
	}{
		{"success", "success", "success", legacyUATTarget, "", domain.DeploymentSucceeded},
		{"wrong evidence", "success", "success", "DEV", "", domain.DeploymentUnknown},
		{"deployment failure", "failed", "failed", "", "", domain.DeploymentFailed},
		{"build failure", "failed", "", "", skippedDeployJobs, domain.DeploymentCIFailed},
		{"build failure with skipped deployment", "failed", "skipped", "", skippedDeployJobs, domain.DeploymentCIFailed},
		{"successful pipeline with skipped deployment", "success", "skipped", "", skippedDeployJobs, domain.DeploymentCIFailed},
		{"successful pipeline with skipped jobs only", "success", "", "", skippedDeployJobs, domain.DeploymentCIFailed},
		{"skipped deployment with earlier started job", "failed", "skipped", "", skippedWithStartedRetry, domain.DeploymentUnknown},
		{"successful pipeline with earlier started job", "success", "skipped", "", skippedWithStartedRetry, domain.DeploymentUnknown},
		{"skipped deployment without a matching job", "failed", "skipped", "", `[]`, domain.DeploymentUnknown},
		{"successful pipeline with an unplayed job", "success", "", "", `[{"id":8,"stage":"deploy","status":"manual","started_at":null}]`, domain.DeploymentUnknown},
		{"skipped deploy job with a runnable retry", "success", "", "", `[{"id":8,"stage":"deploy","status":"skipped","started_at":null},{"id":9,"stage":"deploy","status":"pending","started_at":null}]`, domain.DeploymentUnknown},
		{"skipped deployment while pipeline runs", "running", "skipped", "", "", domain.DeploymentUnknown},
		{"pipeline success alone", "success", "", "", `[]`, domain.DeploymentUnknown},
	} {
		t.Run(tt.name, func(t *testing.T) {
			created := time.Date(2026, 11, 29, 1, 30, 0, 0, time.UTC)
			c := testClient(t, func(r *http.Request) (int, http.Header, string) {
				switch strings.TrimPrefix(r.URL.Path, "/gitlab/api/v4/projects/17") {
				case "/pipelines":
					return 200, nil, fmt.Sprintf(`[{"id":10,"project_id":17,"name":"husky:op-2","source":"api","ref":"preview/release/v1/2","sha":%q,"status":%q,"web_url":"https://gitlab.example/pipelines/10","created_at":%q}]`, sha, tt.pipelineStatus, created.Format(time.RFC3339))
				case "/pipelines/10/variables":
					return 200, nil, fmt.Sprintf(`[{"key":"HUSKY_OPERATION_ID","value":"op-2"},{"key":"HUSKY_RUN_ID","value":"run-2"},{"key":"HUSKY_CANDIDATE_SHA","value":%q},{"key":"HUSKY_ENVIRONMENT","value":%q},{"key":"HUSKY_ARTIFACT_ID","value":"sha256:%s"}]`, sha, legacyUATTarget, digest)
				case "/pipelines/10/jobs":
					if tt.jobs == "" || r.URL.Query().Get("include_retried") != "true" {
						t.Fatalf("unexpected GitLab job lookup: %s", r.URL)
					}
					return 200, nil, tt.jobs
				case "/deployments":
					if tt.deploymentStatus == "" {
						return 200, nil, `[]`
					}
					if tt.deploymentStatus == "skipped" {
						return 200, nil, fmt.Sprintf(`[{"id":7,"ref":"preview/release/v1/2","sha":%q,"status":"skipped","environment":{"name":%q},"deployable":{"id":8,"status":"skipped","started_at":null,"finished_at":null,"pipeline":{"id":10}}}]`, sha, legacyUATTarget)
					}
					return 200, nil, fmt.Sprintf(`[{"id":7,"ref":"preview/release/v1/2","sha":%q,"status":%q,"environment":{"name":%q},"deployable":{"id":8,"status":%q,"finished_at":%q,"pipeline":{"id":10}}}]`, sha, tt.deploymentStatus, legacyUATTarget, tt.deploymentStatus, created.Add(time.Minute).Format(time.RFC3339))
				case "/jobs/8/artifacts/husky-deployment.json":
					return 200, nil, fmt.Sprintf(`{"operation_id":"op-2","run_id":"run-2","candidate_sha":%q,"environment":%q,"artifact_id":"sha256:%s","artifact_sha256":%q}`, sha, tt.artifactEnvironment, digest, digest)
				}
				t.Fatalf("unexpected request %s", r.URL)
				return 500, nil, ""
			})
			claimed := &guard{request: provider.DeploymentRequest{OperationID: "op-2", RunID: "run-2",
				CandidateRef: "refs/heads/preview/release/v1/2", CandidateSHA: sha, Environment: domain.EnvUAT, ArtifactID: "sha256:" + digest}}
			attempt, found, err := NewCI(c, claimed).LookupDeployment(context.Background(), repo, "op-2")
			if err != nil || !found || attempt.Status != tt.want || (attempt.Evidence != nil) != (tt.want == domain.DeploymentSucceeded) {
				t.Fatalf("attempt: %+v, found=%v, error=%v", attempt, found, err)
			}
			if attempt.Evidence != nil && attempt.Evidence.Environment != domain.EnvUAT {
				t.Fatalf("deployment evidence used the physical target as its logical environment: %+v", attempt.Evidence)
			}
		})
	}
}

func TestObserveTargetAfterSkippedDeployment(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	for _, tt := range []struct {
		name, pipelineStatus, jobs, previousStatus, jobName string
		wantID                                              string
		wantError                                           bool
	}{
		{"only an unstarted deployment", "failed", skippedDeployJobs, "", "", "", false},
		{"earlier verified deployment on next page", "failed", skippedDeployJobs, "success", "", "6", false},
		{"earlier verified deployment after a successful pipeline skipped deploy", "success", skippedDeployJobs, "success", "", "6", false},
		{"earlier deployment failure remains unconfirmed", "failed", skippedDeployJobs, "failed", "", "", true},
		{"retried deploy job started", "failed", skippedWithStartedRetry, "success", "", "", true},
		{"missing job start information", "failed", `[{"id":8,"stage":"deploy","status":"skipped"}]`, "success", "", "", true},
		{"pinned job outside deploy stage", "failed", `[{"id":8,"name":"rollout","stage":"promote","status":"skipped","started_at":null},
			{"id":9,"name":"other","stage":"deploy","status":"success","started_at":"2026-11-29T01:30:40Z"}]`, "success", "rollout", "6", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := testClient(t, func(r *http.Request) (int, http.Header, string) {
				switch strings.TrimPrefix(r.URL.Path, "/gitlab/api/v4/projects/17") {
				case "/environments":
					return 200, nil, `[{"id":3,"name":"dev","state":"available"}]`
				case "/deployments":
					if r.URL.Query().Get("page") == "2" {
						return 200, nil, fmt.Sprintf(`[{"id":6,"ref":"preview/dev/previous","sha":%q,"status":%q,"environment":{"id":3,"name":"dev"},"deployable":{"id":5,"status":"success","finished_at":"2026-11-29T01:29:00Z","pipeline":{"id":9}}}]`, sha, tt.previousStatus)
					}
					var header http.Header
					if tt.previousStatus != "" {
						header = http.Header{"X-Next-Page": {"2"}}
					}
					return 200, header, fmt.Sprintf(`[{"id":7,"ref":"preview/dev/failed","sha":%q,"status":"skipped","environment":{"id":3,"name":"dev"},"deployable":{"id":8,"name":%q,"status":"skipped","started_at":null,"finished_at":null,"pipeline":{"id":10}}}]`, sha, tt.jobName)
				case "/pipelines/10":
					if tt.jobName != "" {
						return 200, nil, fmt.Sprintf(`{"id":10,"project_id":17,"name":"husky:skipped-op","source":"api","status":%q,"ref":"preview/dev/failed","sha":%q,"web_url":"https://gitlab.example/pipelines/10"}`, tt.pipelineStatus, sha)
					}
					return 200, nil, fmt.Sprintf(`{"id":10,"project_id":17,"status":%q,"ref":"preview/dev/failed","sha":%q,"web_url":"https://gitlab.example/pipelines/10"}`, tt.pipelineStatus, sha)
				case "/pipelines/10/variables":
					config := fmt.Sprintf(`{"targetId":"dev","environment":"dev","ci":{"triggerMode":"after_merge","deploymentJob":%q,"artifactPaths":[]}}`, tt.jobName)
					return 200, nil, fmt.Sprintf(`[{"key":"HUSKY_OPERATION_ID","value":"skipped-op"},{"key":"HUSKY_RUN_ID","value":"skipped-run"},
						{"key":"HUSKY_CANDIDATE_SHA","value":%q},{"key":"HUSKY_ENVIRONMENT","value":"dev"},{"key":"HUSKY_LOGICAL_ENVIRONMENT","value":"DEV"},
						{"key":"HUSKY_TARGET_CONFIG","value":%q},{"key":"HUSKY_DEPLOYMENT_JOB","value":%q}]`, sha, config, tt.jobName)
				case "/pipelines/10/jobs":
					if r.URL.Query().Get("include_retried") != "true" {
						t.Fatalf("lookup omitted retried GitLab jobs: %s", r.URL)
					}
					return 200, nil, tt.jobs
				case "/pipelines/9":
					return 200, nil, fmt.Sprintf(`{"id":9,"project_id":17,"name":"husky:previous-op","source":"api","status":"success","ref":"preview/dev/previous","sha":%q,"web_url":"https://gitlab.example/pipelines/9"}`, sha)
				case "/pipelines/9/variables":
					return 200, nil, fmt.Sprintf(`[{"key":"HUSKY_OPERATION_ID","value":"previous-op"},{"key":"HUSKY_RUN_ID","value":"previous-run"},{"key":"HUSKY_CANDIDATE_SHA","value":%q},{"key":"HUSKY_ENVIRONMENT","value":"dev"},{"key":"HUSKY_LOGICAL_ENVIRONMENT","value":"DEV"}]`, sha)
				case "/jobs/5/artifacts/husky-deployment.json":
					return 200, nil, fmt.Sprintf(`{"operation_id":"previous-op","run_id":"previous-run","candidate_sha":%q,"environment":"dev","artifact_id":"sha256:%s","artifact_sha256":%q}`, sha, digest, digest)
				default:
					t.Fatalf("unexpected GitLab request %s", r.URL)
					return 500, nil, ""
				}
			})
			evidence, err := NewCI(client, nil).ObserveTarget(t.Context(), repo, "dev")
			if (err != nil) != tt.wantError {
				t.Fatalf("ObserveTarget: evidence=%+v, error=%v", evidence, err)
			}
			if tt.wantID == "" {
				if evidence != nil {
					t.Fatalf("unexpected deployment evidence: %+v", evidence)
				}
			} else if evidence == nil || evidence.DeploymentID != tt.wantID || evidence.SHA != sha {
				t.Fatalf("wrong previous deployment evidence: %+v", evidence)
			}
		})
	}
}
