package release

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/gitlab"
	"husky/internal/orchestration"
	"husky/internal/provider"
	"husky/internal/store"
)

func TestPublishRecoversRejectedAndUnconfirmedDispatches(t *testing.T) {
	db := releaseDatabase(t)
	git := newReleaseGit(t)
	fixture := seedRelease(t, db, git, "production")
	ledger := orchestration.NewStore(db.Pool())
	state := NewStore(db, ledger)
	api := releaseAPI(t, db, state)
	approval := callRelease[Approval](t, api, http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
	request := PublishRequest{Selection: fixture.selection, ApprovalID: approval.ID}
	publish := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
	path := "/api/v1/publishes/" + publish.ID

	platform := &productionGitLab{git: git, reject: true}
	client := gitlab.New(&http.Client{Transport: platform}, func(context.Context, domain.RepositoryID) (gitlab.Connection, error) {
		return gitlab.Connection{BaseURL: "https://gitlab.example", AllowAnonymous: true,
			Environments: map[domain.Environment]string{domain.EnvPROD: "production"}}, nil
	}, nil)
	worker := NewWorker(state, git, git.executor, gitlab.NewCI(client, ledger), WorkerOptions{})
	runReleaseStep(t, worker) // Fast-forward main.
	runReleaseStep(t, worker) // Persist the first operation.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	interrupted := NewWorker(state, git, git.executor, cancelAfterDispatch{CI: worker.ci, cancel: cancel}, WorkerOptions{})
	if err := interrupted.RunOnce(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected interruption after storing the rejection, got %v", err)
	}
	if len(platform.posts) != 1 {
		t.Fatalf("expected one pipeline POST, got %d", len(platform.posts))
	}
	first := platform.posts[0].OperationID
	checkPublicationReservation(t, db, first, true)

	// The worker must recover the rejection from PostgreSQL without a second POST.
	ledger = orchestration.NewStore(db.Pool())
	worker = NewWorker(NewStore(db, ledger), git, git.executor, gitlab.NewCI(client, ledger), WorkerOptions{})
	if _, err := db.Pool().Exec(t.Context(), `UPDATE release_publish_jobs
		SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, publish.ID); err != nil {
		t.Fatal(err)
	}
	runReleaseStep(t, worker)
	rejected := callRelease[Publish](t, api, http.MethodGet, path, nil, http.StatusOK)
	if rejected.Status != Retryable || rejected.Code != "production_dispatch_rejected" ||
		rejected.ApprovalID != approval.ID || rejected.MainSHA != git.candidate ||
		rejected.Reason != "GitLab 回報：CI 的 workflow 規則阻止建立 pipeline。請修正 CI 設定後續作同一批發版。" ||
		rejected.ReasonCode != "production_workflow_filtered" || len(platform.posts) != 1 || git.main(t) != git.candidate {
		t.Fatalf("recovered rejection: %+v, POST count %d", rejected, len(platform.posts))
	}
	checkPublicationReservation(t, db, first, false)
	var notificationStatus string
	err := db.Pool().QueryRow(t.Context(), `SELECT payload->>'status' FROM deployment_webhook_events
		WHERE operation_id = $1 AND target_id = 'prod' AND type = 'deploy_failed'`, first).Scan(&notificationStatus)
	if err != nil || notificationStatus != string(domain.DeploymentCIFailed) {
		t.Fatalf("recovered rejection notification: %q, %v", notificationStatus, err)
	}
	j, err := scanJob(db.Pool().QueryRow(t.Context(), "SELECT "+jobFields+" FROM release_publish_jobs WHERE id=$1", publish.ID))
	if err != nil || len(j.deployments) != 1 || j.deployments[0].Status != domain.DeploymentCIFailed ||
		j.deployments[0].FinishedAt == nil || j.deployments[0].Pipeline != nil {
		t.Fatalf("rejected attempt history: %+v, %v", j.deployments, err)
	}

	platform.reject, platform.loseResponse = false, true
	var responses [2]Publish
	var submits sync.WaitGroup
	for i := range responses {
		submits.Go(func() {
			responses[i] = callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
		})
	}
	submits.Wait()
	for _, resumed := range responses {
		if resumed.ID != publish.ID || resumed.Status != Publishing || resumed.ApprovalID != approval.ID {
			t.Fatalf("retry changed the publish job: %+v", resumed)
		}
	}
	runReleaseStep(t, worker) // Reserve the next attempt.
	runReleaseStep(t, worker) // GitLab accepts the POST but the response is lost.
	if len(platform.posts) != 2 {
		t.Fatalf("expected one new pipeline POST, got %d total", len(platform.posts))
	}
	second := platform.posts[1].OperationID
	for _, req := range platform.posts {
		if first == second || req.RunID != approval.RunID || req.ArtifactID != approval.ArtifactID ||
			req.CandidateSHA != git.candidate || req.TargetEnvironment != "production" ||
			req.CandidateRef != "refs/heads/preview/production/"+publish.ID {
			t.Fatalf("unexpected production dispatches: %+v", platform.posts)
		}
	}
	checkPublicationReservation(t, db, second, true)
	ledger = orchestration.NewStore(db.Pool())
	state = NewStore(db, ledger)
	worker = NewWorker(state, git, git.executor, gitlab.NewCI(client, ledger), WorkerOptions{})
	makePublishDue(t, db, publish.ID)
	runReleaseStep(t, worker) // The accepted pipeline is temporarily invisible.
	pending := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
	if pending.ID != publish.ID || pending.Status != Publishing || pending.Code != "production_lookup_pending" ||
		pending.Pipeline != nil || len(platform.posts) != 2 {
		t.Fatalf("lost response permitted another dispatch: %+v, POST count %d", pending, len(platform.posts))
	}
	platform.visible = true
	makePublishDue(t, db, publish.ID)
	runReleaseStep(t, worker) // Pipeline is known, but reading the artifact fails.
	pending = callRelease[Publish](t, api, http.MethodGet, path, nil, http.StatusOK)
	if pending.Status != Publishing || pending.Code != "production_lookup_pending" ||
		pending.Pipeline == nil || pending.Pipeline.ID != "2" {
		t.Fatalf("missing evidence did not preserve the known pipeline: %+v", pending)
	}
	checkPublicationReservation(t, db, second, true)
	var pendingNotifications int
	if err := db.Pool().QueryRow(t.Context(), `SELECT count(*) FROM deployment_webhook_events WHERE operation_id = $1`, second).
		Scan(&pendingNotifications); err != nil || pendingNotifications != 0 {
		t.Fatalf("unverified deployment notified %d times: %v", pendingNotifications, err)
	}

	platform.evidenceAvailable = true
	makePublishDue(t, db, publish.ID)
	runReleaseStep(t, worker)
	runReleaseStep(t, worker)
	target, err := state.target(t.Context(), fixture.boardID)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := ledger.RecordDispatchRejection(t.Context(), target.repo, second, provider.DispatchRejectedByWorkflow)
	if err != nil || saved {
		t.Fatalf("late rejection changed a completed dispatch: saved=%v, %v", saved, err)
	}
	completed := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
	archives := callRelease[[]Archive](t, api, http.MethodGet, "/api/v1/boards/"+fixture.boardID+"/archives", nil, http.StatusOK)
	if completed.Status != Succeeded || len(archives) != 1 || completed.ArchiveID != archives[0].ID ||
		archives[0].ProductionDeployment == nil || archives[0].ProductionDeployment.Pipeline.ID != "2" ||
		archives[0].ProductionDeployment.SHA != approval.SHA || archives[0].ProductionDeployment.ArtifactID != approval.ArtifactID ||
		len(platform.posts) != 2 || git.main(t) != approval.SHA {
		t.Fatalf("same-batch recovery = %+v, archives = %+v, POST count = %d", completed, archives, len(platform.posts))
	}
	checkPublicationReservation(t, db, second, false)

	next := seedNextVerifiedBatch(t, db, fixture, git)
	nextApproval := callRelease[Approval](t, api, http.MethodPost, next.path("approvals"), next.selection, http.StatusCreated)
	followUp := callRelease[Publish](t, api, http.MethodPost, next.path("publish"),
		PublishRequest{Selection: next.selection, ApprovalID: nextApproval.ID}, http.StatusAccepted)
	platform.loseResponse = false
	for range 3 {
		runReleaseStep(t, worker)
	}
	makePublishDue(t, db, followUp.ID)
	runReleaseStep(t, worker)
	runReleaseStep(t, worker)
	followUp = callRelease[Publish](t, api, http.MethodGet, "/api/v1/publishes/"+followUp.ID, nil, http.StatusOK)
	if followUp.Status != Succeeded || followUp.MainSHA != git.next || len(platform.posts) != 3 {
		t.Fatalf("next batch did not finish: %+v, POST count %d", followUp, len(platform.posts))
	}
}

func checkPublicationReservation(t *testing.T, db *store.Store, operationID string, want bool) {
	t.Helper()
	var reserved, open bool
	err := db.Pool().QueryRow(t.Context(), `SELECT closed_at IS NULL,
		EXISTS (SELECT 1 FROM orchestration_target_reservations p WHERE p.operation_id=d.operation_id)
		FROM orchestration_dispatches d WHERE d.operation_id=$1`, operationID).Scan(&open, &reserved)
	if err != nil || open != want || reserved != want {
		t.Fatalf("operation %s: open=%v reserved=%v want=%v (%v)", operationID, open, reserved, want, err)
	}
}

func seedNextVerifiedBatch(t *testing.T, db *store.Store, previous releaseFixture, git releaseGit) releaseFixture {
	t.Helper()
	next := releaseFixture{boardID: previous.boardID, selection: Selection{ArtifactID: "sha256:" + strings.Repeat("b", 64)}}
	snapshot := domain.RunSnapshot{ListRevision: 1, BaseSHA: git.candidate, Cards: []domain.CardSnapshot{}}
	evidence := domain.DeploymentEvidence{Environment: domain.EnvUAT, SHA: git.next, ArtifactID: next.selection.ArtifactID,
		Pipeline: domain.Pipeline{ID: "uat-2", URL: "https://gitlab.example/1/-/pipelines/uat-2"}, DeploymentID: "uat-second", DeployedAt: time.Now().UTC()}
	err := pgx.BeginFunc(t.Context(), db.Pool(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), `INSERT INTO board_lists (board_id,kind,position,release_key)
			VALUES ($1,'release',(SELECT max(position)+1 FROM board_lists WHERE board_id=$1),'r2') RETURNING id`,
			next.boardID).Scan(&next.listID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO orchestration_runs
			(board_id,list_id,release_key,environment,created_at,snapshot,base_ref,preview_ref,candidate_sha,status)
			VALUES ($1,$2,'r2','UAT',clock_timestamp(),$3,'refs/heads/main','refs/heads/preview/release/r2/confirmed',$4,'succeeded') RETURNING id`,
			next.boardID, next.listID, snapshot, git.next).Scan(&next.selection.RunID); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO orchestration_dispatches
			(operation_id,board_id,run_id,candidate_ref,candidate_sha,environment,target_environment)
			VALUES ('second-uat',$1,$2,'refs/heads/preview/release/r2/confirmed',$3,'UAT','UAT')`,
			next.boardID, next.selection.RunID, git.next); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO orchestration_deployments
			(operation_id,status,started_at,pipeline_id,pipeline_url,deployment_id,evidence)
			VALUES ('second-uat','succeeded',clock_timestamp(),$1,$2,$3,$4)`,
			evidence.Pipeline.ID, evidence.Pipeline.URL, evidence.DeploymentID, evidence); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `UPDATE orchestration_environments
			SET current_operation_id='second-uat', last_success_operation_id='second-uat'
			WHERE board_id=$1 AND environment='UAT'`, next.boardID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return next
}

type cancelAfterDispatch struct {
	provider.CI
	cancel context.CancelFunc
}

func (c cancelAfterDispatch) StartDeployment(ctx context.Context, repo domain.RepositoryID, req provider.DeploymentRequest) (domain.Pipeline, error) {
	pipeline, err := c.CI.StartDeployment(ctx, repo, req)
	c.cancel()
	return pipeline, err
}

type productionGitLab struct {
	git                           releaseGit
	reject, loseResponse, visible bool
	evidenceAvailable             bool
	posts                         []provider.DeploymentRequest
	accepted                      provider.DeploymentRequest
	pipelineID                    int
	variables                     []struct{ Key, Value string }
}

func (p *productionGitLab) RoundTrip(r *http.Request) (*http.Response, error) {
	respond := func(status int, value any) (*http.Response, error) {
		body, err := json.Marshal(value)
		return &http.Response{Request: r, StatusCode: status, Body: io.NopCloser(bytes.NewReader(body))}, err
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/api/v4/projects/1")
	if !ok {
		return nil, fmt.Errorf("unexpected project: %s", r.URL.Path)
	}
	pipeline := func(status string) map[string]any {
		return map[string]any{"id": p.pipelineID, "project_id": 1, "name": "husky:" + p.accepted.OperationID, "source": "api",
			"sha": p.accepted.CandidateSHA, "ref": strings.TrimPrefix(p.accepted.CandidateRef, "refs/heads/"), "status": status,
			"web_url": fmt.Sprintf("https://gitlab.example/1/-/pipelines/%d", p.pipelineID), "created_at": "2026-11-29T01:30:00Z"}
	}
	switch path {
	case "/pipelines":
		if p.visible && p.accepted.OperationID != "" && r.URL.Query().Get("name") == "husky:"+p.accepted.OperationID && r.URL.Query().Get("source") == "api" {
			return respond(http.StatusOK, []any{pipeline("success")})
		}
		return respond(http.StatusOK, []any{})
	case "/pipeline":
		var input struct {
			Ref       string
			Variables []struct{ Key, Value string }
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			return nil, err
		}
		variables := make(map[string]string)
		for _, variable := range input.Variables {
			variables[variable.Key] = variable.Value
		}
		request := provider.DeploymentRequest{OperationID: variables["HUSKY_OPERATION_ID"], RunID: variables["HUSKY_RUN_ID"],
			CandidateRef: input.Ref, CandidateSHA: variables["HUSKY_CANDIDATE_SHA"],
			TargetEnvironment: variables["HUSKY_ENVIRONMENT"], ArtifactID: variables["HUSKY_ARTIFACT_ID"]}
		p.posts = append(p.posts, request)
		if p.reject {
			return respond(http.StatusBadRequest, json.RawMessage(`{"message":{"base":["The pipeline did not run. Review the workflow:rules configuration for the pipeline."]}}`))
		}
		p.accepted, p.variables, p.pipelineID = request, input.Variables, len(p.posts)
		if p.loseResponse {
			return nil, io.ErrUnexpectedEOF
		}
		return respond(http.StatusCreated, pipeline("created"))
	case fmt.Sprintf("/pipelines/%d/variables", p.pipelineID):
		return respond(http.StatusOK, p.variables)
	case "/deployments":
		return respond(http.StatusOK, []any{map[string]any{"id": p.pipelineID, "status": "success",
			"sha": p.accepted.CandidateSHA, "ref": p.accepted.CandidateRef, "environment": map[string]string{"name": p.accepted.TargetEnvironment},
			"deployable": map[string]any{"id": 90, "status": "success", "finished_at": "2026-11-29T01:31:00Z",
				"pipeline": map[string]int{"id": p.pipelineID}}}})
	case "/jobs/90/artifacts/husky-deployment.json":
		if !p.evidenceAvailable {
			return respond(http.StatusServiceUnavailable, map[string]string{"message": "artifact unavailable"})
		}
		return respond(http.StatusOK, map[string]string{
			"operation_id": p.accepted.OperationID, "run_id": p.accepted.RunID, "candidate_sha": p.accepted.CandidateSHA,
			"environment": p.accepted.TargetEnvironment, "artifact_id": p.accepted.ArtifactID, "artifact_sha256": strings.TrimPrefix(p.accepted.ArtifactID, "sha256:"),
		})
	}
	if ref, ok := strings.CutPrefix(path, "/repository/branches/"); ok {
		sha, found, err := p.git.LookupRef(r.Context(), p.git.repo, "refs/heads/"+ref)
		if err != nil || !found {
			return nil, fmt.Errorf("checking production ref %s: found=%v, %v", ref, found, err)
		}
		return respond(http.StatusOK, map[string]any{"name": ref, "commit": map[string]string{"id": sha}})
	}
	return nil, fmt.Errorf("unexpected GitLab request: %s %s", r.Method, r.URL.Path)
}
