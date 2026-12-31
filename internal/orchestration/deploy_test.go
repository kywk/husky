package orchestration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/message"
	"husky/internal/provider"
	"husky/internal/server"
)

type deploymentCI struct {
	guard   *Store
	reports map[string]domain.DeploymentAttempt
	current map[domain.Environment]*domain.DeploymentEvidence
	starts  int
	lost    bool
}

func (c *deploymentCI) StartDeployment(ctx context.Context, repo domain.RepositoryID, req provider.DeploymentRequest) (domain.Pipeline, error) {
	claimed, err := c.guard.ClaimDispatch(ctx, repo, req)
	if err != nil {
		return domain.Pipeline{}, err
	}
	if !claimed {
		return domain.Pipeline{}, errors.New("dispatch claim already taken")
	}
	c.starts++
	if c.lost {
		return domain.Pipeline{}, errors.New("pipeline response lost")
	}
	return domain.Pipeline{ID: "pipeline-" + req.OperationID, URL: "https://git.example.test/pipelines/" + req.OperationID}, nil
}

func (c *deploymentCI) LookupDeployment(_ context.Context, _ domain.RepositoryID, operationID string) (domain.DeploymentAttempt, bool, error) {
	a, found := c.reports[operationID]
	return a, found, nil
}

func (c *deploymentCI) ObserveEnvironment(_ context.Context, _ domain.RepositoryID, env domain.Environment) (*domain.DeploymentEvidence, error) {
	return c.current[env], nil
}

type deploymentGit struct {
	*testGit
	failFixed   bool
	fixedWrites int
}

func (g *deploymentGit) CompareAndSwapRef(_ context.Context, _ domain.RepositoryID, update provider.RefUpdate) error {
	if g.repo.refs[update.Ref] != update.ExpectedSHA {
		return provider.ErrRefChanged
	}
	if update.NewSHA == "" {
		delete(g.repo.refs, update.Ref)
		return nil
	}
	if g.failFixed {
		return errors.New("fixed branch was not writable")
	}
	g.repo.refs[update.Ref] = update.NewSHA
	g.fixedWrites++
	return nil
}

func deploymentFixture(t *testing.T) (*fixture, *deploymentCI, *deploymentGit) {
	t.Helper()
	f := testPostgres(t)
	ci := &deploymentCI{guard: f.store, reports: map[string]domain.DeploymentAttempt{}, current: map[domain.Environment]*domain.DeploymentEvidence{}}
	git := &deploymentGit{testGit: f.git}
	f.work = f.withProviders(f.repo, git, ci)
	f.initializeEnvironments()
	return f, ci, git
}

func (f *fixture) withProviders(repo provider.Repository, git provider.GitExecutor, ci provider.CI) *Worker {
	return NewWorker(NewStore(f.db.Pool()), repo, git, ci, WorkerOptions{Clock: func() time.Time { return f.now }})
}

func (f *fixture) phase(count int) {
	f.t.Helper()
	for range count {
		check(f.t, f.work.Step(f.ctx))
	}
}

func (f *fixture) buildNext(listID string) domain.Run {
	f.t.Helper()
	check(f.t, f.work.Schedule(f.ctx))
	f.phase(2)
	runs := f.runs()
	if len(runs) == 0 || runs[0].ListID != listID || runs[0].Status != domain.RunDeploying || len(runs[0].Deployments) != 1 {
		f.t.Fatalf("expected a reserved deployment for list %s, got %+v", listID, runs)
	}
	return runs[0]
}

func (f *fixture) run(id string) domain.Run {
	f.t.Helper()
	run, err := f.store.GetRun(f.ctx, f.board.ID, id)
	check(f.t, err)
	return run
}

func (f *fixture) success(ci *deploymentCI, run domain.Run) *domain.DeploymentEvidence {
	f.t.Helper()
	attempt := f.run(run.ID).Deployments[0]
	pipeline := attempt.Pipeline
	if pipeline == nil {
		pipeline = &domain.Pipeline{ID: "pipeline-" + attempt.OperationID, URL: "https://git.example.test/pipelines/" + attempt.OperationID}
	}
	evidence := &domain.DeploymentEvidence{
		Environment: run.Environment, SHA: run.CandidateSHA, ArtifactID: "artifact-" + attempt.OperationID,
		DeploymentID: "deploy-" + attempt.OperationID, Pipeline: *pipeline, DeployedAt: f.now,
	}
	ci.current[run.Environment] = evidence
	ci.reports[attempt.OperationID] = domain.DeploymentAttempt{
		OperationID: attempt.OperationID, Status: domain.DeploymentSucceeded, Evidence: evidence,
	}
	return evidence
}

func TestPostgresUATRecoveryAndDownstream(t *testing.T) {
	f, ci, git := deploymentFixture(t)
	a, b := f.release("A", 3), f.release("B", 4)
	sit, dev := f.list(domain.ListSIT), f.list(domain.ListDEV)
	f.card(a, "PAY-1", sha("b"), 0)
	f.card(b, "PAY-2", sha("c"), 0)
	f.card(sit, "PAY-3", sha("d"), 0)
	f.card(dev, "PAY-4", sha("e"), 0)
	f.queue(a, true)
	f.now = f.now.Add(time.Second)
	f.queue(b, true)
	f.now = f.now.Add(10 * time.Second)
	scheduled := make(chan error, 4)
	for range cap(scheduled) {
		go func() { scheduled <- f.withProviders(f.repo, git, ci).Schedule(f.ctx) }()
	}
	for range cap(scheduled) {
		check(t, <-scheduled)
	}
	if len(f.runs()) != 1 {
		t.Fatal("concurrent schedulers did not reserve exactly one UAT run")
	}
	runA := f.buildNext(a)
	f.phase(1)
	f.now = f.now.Add(5 * time.Second)
	first := f.success(ci, runA)
	f.phase(3) // record success, synchronize the fixed branch, clean up the preview
	if got := f.run(runA.ID); got.Status != domain.RunSucceeded || got.Deployments[0].Evidence.SHA != first.SHA {
		t.Fatalf("A did not become the confirmed release: %+v", got)
	}

	runB := f.buildNext(b)
	f.phase(1)
	uat := f.environments()[domain.EnvUAT]
	if uat.State != domain.EnvironmentDeploying || uat.Current == nil || uat.Current.RunID != runA.ID ||
		uat.Active == nil || uat.Active.RunID != runB.ID {
		t.Fatalf("current A and deploying B should coexist: %+v", uat)
	}
	opB := runB.Deployments[0].OperationID
	ci.reports[opB] = domain.DeploymentAttempt{OperationID: opB, Status: domain.DeploymentUnknown}
	f.now = f.now.Add(5 * time.Second)
	f.phase(1)
	uat = f.environments()[domain.EnvUAT]
	if uat.State != domain.EnvironmentUnknown || uat.Current != nil || uat.LastSuccessful == nil ||
		uat.LastSuccessful.RunID != runA.ID || uat.Active == nil || uat.Active.RunID != runB.ID {
		t.Fatalf("unknown B should hide current and preserve A: %+v", uat)
	}
	// The inbox wakes a known, current pipeline; an old pipeline cannot mutate the environment.
	check(t, pgx.BeginFunc(f.ctx, f.db.Pool(), func(tx pgx.Tx) error {
		return f.store.WakePipeline(f.ctx, tx, f.board.Repository.RepositoryID, first.Pipeline.ID)
	}))
	f.phase(1)
	if got := f.run(runB.ID); got.Status != domain.RunAwaitingReconciliation {
		t.Fatalf("old pipeline changed the active run: %+v", got)
	}

	f.work = f.withProviders(f.repo, git, ci)
	confirmed := f.success(ci, runB)
	bad := *confirmed
	bad.SHA = first.SHA
	ci.reports[opB] = domain.DeploymentAttempt{OperationID: opB, Status: domain.DeploymentSucceeded, Evidence: &bad}
	check(t, f.store.RetryRun(f.ctx, f.board.ID, runB.ID, f.now))
	f.phase(1)
	if got := f.run(runB.ID); got.Status != domain.RunAwaitingReconciliation || got.Deployments[0].Evidence != nil {
		t.Fatalf("mismatched SHA was accepted: %+v", got)
	}
	f.success(ci, runB)
	check(t, f.store.RetryRun(f.ctx, f.board.ID, runB.ID, f.now))
	f.phase(1)
	git.failFixed = true
	f.phase(1)
	uat = f.environments()[domain.EnvUAT]
	if uat.State != domain.EnvironmentConfirmed || uat.Current == nil || uat.Current.RunID != runB.ID ||
		uat.Active != nil || f.run(runB.ID).Status != domain.RunRefSyncPending || ci.starts != 2 {
		t.Fatalf("success evidence should survive ref failure: %+v starts=%d", uat, ci.starts)
	}
	f.now = f.now.Add(time.Minute)
	check(t, f.work.Schedule(f.ctx))
	if len(f.runs()) != 2 {
		t.Fatal("downstream ran before the UAT ref was synchronized")
	}

	f.work = f.withProviders(f.repo, git, ci)
	git.failFixed = false
	check(t, f.store.RetryRun(f.ctx, f.board.ID, runB.ID, f.now))
	f.phase(2)
	if git.repo.refs["refs/heads/husky/release/B"] != confirmed.SHA || ci.starts != 2 || git.fixedWrites != 2 {
		t.Fatalf("ref-only retry wrote wrong result or dispatched again: starts=%d refs=%v", ci.starts, git.repo.refs)
	}
	if _, exists := git.repo.refs[runB.PreviewRef]; exists {
		t.Fatal("verified preview was not cleaned up")
	}

	f.now = f.now.Add(10 * time.Second)
	runSIT := f.buildNext(sit)
	if u := runSIT.Snapshot.Upstream; u == nil || u.RunID != runB.ID || u.SHA != confirmed.SHA ||
		len(runSIT.Steps) != 2 || runSIT.Steps[0].Kind != domain.StepUpstream || runSIT.Steps[1].InputSHA != sha("d") {
		t.Fatalf("SIT did not inherit confirmed B before its own card: %+v", runSIT)
	}
	f.phase(1)
	f.now = f.now.Add(5 * time.Second)
	f.success(ci, runSIT)
	f.phase(3)
	f.now = f.now.Add(10 * time.Second)
	runDEV := f.buildNext(dev)
	if u := runDEV.Snapshot.Upstream; u == nil || u.RunID != runSIT.ID ||
		len(runDEV.Steps) != 2 || runDEV.Steps[0].Kind != domain.StepUpstream || runDEV.Steps[1].InputSHA != sha("e") {
		t.Fatalf("DEV did not inherit confirmed SIT before its own card: %+v", runDEV)
	}
}

func TestPostgresLostDispatchPreservesNewerIntent(t *testing.T) {
	f, ci, git := deploymentFixture(t)
	list := f.release("A", 3)
	f.queue(list, true)
	f.now = f.now.Add(10 * time.Second)
	run := f.buildNext(list)
	ci.lost = true
	f.phase(1)
	opID := run.Deployments[0].OperationID
	if got := f.run(run.ID); got.Status != domain.RunAwaitingReconciliation || ci.starts != 1 {
		t.Fatalf("unexpected lost-POST state: %+v starts=%d", got, ci.starts)
	}
	f.queue(list, true)
	f.now = f.now.Add(10 * time.Second)
	f.work = f.withProviders(f.repo, git, ci)
	f.phase(2)
	check(t, f.work.Schedule(f.ctx))
	if len(f.runs()) != 1 || ci.starts != 1 || len(f.environments()[domain.EnvUAT].Queue) != 1 {
		t.Fatal("claimed external operation was repeated or consumed the newer intent")
	}
	if _, claimed, err := f.store.ClaimedDispatch(f.ctx, f.board.Repository.RepositoryID, opID); err != nil || !claimed {
		t.Fatalf("dispatch state did not survive restart: claimed=%v err=%v", claimed, err)
	}
	f.success(ci, run)
	f.now = f.now.Add(5 * time.Second)
	f.phase(3)
	f.now = f.now.Add(time.Second)
	next := f.buildNext(list)
	if next.ID == run.ID || next.Snapshot.ListRevision != 3 || next.Deployments[0].OperationID == opID || ci.starts != 1 {
		t.Fatalf("new revision was not preserved separately: %+v", next)
	}
}

func TestPostgresDeploymentFailuresKeepObservedVersion(t *testing.T) {
	f, ci, git := deploymentFixture(t)
	a, b := f.release("A", 3), f.release("B", 4)
	f.card(a, "PAY-1", sha("b"), 0)
	f.card(b, "PAY-2", sha("c"), 0)
	f.queue(a, true)
	f.now = f.now.Add(10 * time.Second)
	first := f.buildNext(a)
	f.phase(1)
	f.now = f.now.Add(5 * time.Second)
	f.success(ci, first)
	f.phase(3)
	var successes int
	check(t, f.db.Pool().QueryRow(f.ctx, `SELECT count(*) FROM deployment_webhook_events
		WHERE run_id = $1 AND type = 'deploy_succeeded' AND target_id = 'uat'`, first.ID).Scan(&successes))
	if successes != 1 {
		t.Fatalf("verified UAT result produced %d notifications", successes)
	}
	for _, status := range []domain.DeploymentStatus{domain.DeploymentCIFailed, domain.DeploymentFailed} {
		f.now = f.now.Add(time.Second)
		f.queue(b, true)
		f.now = f.now.Add(10 * time.Second)
		failed := f.buildNext(b)
		f.phase(1)
		f.now = f.now.Add(5 * time.Second)
		op := failed.Deployments[0].OperationID
		ci.reports[op] = domain.DeploymentAttempt{OperationID: op, Status: status}
		f.phase(3)
		result, env := f.run(failed.ID), f.environments()
		if result.Status != domain.RunFailed || result.Deployments[0].Status != status ||
			env[domain.EnvUAT].Current == nil || env[domain.EnvUAT].Current.RunID != first.ID ||
			env[domain.EnvSIT].WaitingReason != "等待 UAT" ||
			env[domain.EnvSIT].WaitingReasonCode != "upstream_busy" || env[domain.EnvSIT].WaitingReasonParams["target"] != "UAT" || git.fixedWrites != 1 {
			t.Fatalf("failure changed the confirmed release or published a fixed branch: %+v", result)
		}
		want := message.CIFailed
		if status == domain.DeploymentFailed {
			want = message.DeploymentFailed
		}
		if !reflect.DeepEqual(result.Message, want) || !reflect.DeepEqual(result.Deployments[0].Message, want) {
			t.Fatalf("saved reasons = %+v, %+v, want %+v", result.Message, result.Deployments[0].Message, want)
		}
		var recorded string
		check(t, f.db.Pool().QueryRow(f.ctx, `SELECT payload->>'status' FROM deployment_webhook_events
			WHERE operation_id = $1 AND type = 'deploy_failed' AND target_id = 'uat'`, op).Scan(&recorded))
		if recorded != string(status) {
			t.Fatalf("notification status %q does not match %q", recorded, status)
		}
	}
}

func TestPostgresDispatchClaimAndRunnerAuthorization(t *testing.T) {
	f, _, _ := deploymentFixture(t)
	list := f.release("A", 3)
	f.queue(list, true)
	f.now = f.now.Add(10 * time.Second)
	run := f.buildNext(list)
	id := run.Deployments[0].OperationID
	req := provider.DeploymentRequest{OperationID: id, RunID: run.ID, CandidateRef: run.PreviewRef,
		CandidateSHA: run.CandidateSHA, Environment: domain.EnvUAT,
		TargetEnvironment: run.TargetEnvironment, TargetConfig: run.TargetConfig}
	repo := f.board.Repository.RepositoryID
	srv, err := server.New(f.db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: "test-admin"})
	check(t, err)
	t.Setenv("T08_RUNNER_TEST_TOKEN", "test-runner")
	t.Setenv("HUSKY_RUNNER_TOKEN_REFS", `{"`+repo.Instance+`/42":"env:T08_RUNNER_TEST_TOKEN"}`)
	tokens, err := RunnerTokens()
	check(t, err)
	RegisterRoutes(srv, f.store, tokens)
	body := runnerRequest{ProjectID: repo.ProjectID, RunID: run.ID, CandidateRef: run.PreviewRef,
		CandidateSHA: run.CandidateSHA, Environment: "UAT"}
	validate := func(value runnerRequest, token string, want int) {
		t.Helper()
		payload, err := json.Marshal(value)
		check(t, err)
		request := httptest.NewRequest("POST", "/api/v1/internal/deployments/"+id+"/validate", bytes.NewReader(payload))
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		srv.ServeHTTP(response, request)
		if response.Code != want {
			t.Fatalf("runner response %d, expected %d: %s", response.Code, want, response.Body.String())
		}
	}
	validate(body, "test-runner", 403)

	bad := req
	bad.ArtifactID = "tampered"
	claimed, err := f.store.ClaimDispatch(f.ctx, repo, bad)
	check(t, err)
	if claimed {
		t.Fatal("changed artifact was allowed to claim")
	}
	tamperedConfig := *req.TargetConfig
	job := "different-job"
	tamperedConfig.CI.DeploymentJob = &job
	bad = req
	bad.TargetConfig = &tamperedConfig
	claimed, err = f.store.ClaimDispatch(f.ctx, repo, bad)
	check(t, err)
	if claimed {
		t.Fatal("changed target CI was allowed to claim")
	}
	badRepo := repo
	badRepo.ProjectID = "43"
	claimed, err = f.store.ClaimDispatch(f.ctx, badRepo, req)
	check(t, err)
	if claimed {
		t.Fatal("wrong project was allowed to claim")
	}
	type claim struct {
		claimed bool
		err     error
	}
	results := make(chan claim, 8)
	for range cap(results) {
		go func() {
			ok, err := f.store.ClaimDispatch(f.ctx, repo, req)
			results <- claim{ok, err}
		}()
	}
	granted := 0
	for range cap(results) {
		result := <-results
		check(t, result.err)
		if result.claimed {
			granted++
		}
	}
	if granted != 1 {
		t.Fatalf("claim count = %d, expected 1", granted)
	}
	validate(body, "test-runner", 204)
	tampered := body
	tampered.CandidateSHA = strings.Repeat("1", 40)
	validate(tampered, "test-runner", 403)
	validate(body, "test-admin", 403)
	srv, err = server.New(f.db, server.Options{Identity: namedDeploymentIdentity{}, NamedUsersAreGlobalAdmins: true})
	check(t, err)
	RegisterRoutes(srv, f.store, tokens)
	validate(body, "named-deployer", 403)
	validate(body, "test-runner", 204)

	rejection := provider.DispatchRejectedByWorkflow
	saved, err := f.store.RecordDispatchRejection(f.ctx, badRepo, id, rejection)
	check(t, err)
	if saved {
		t.Fatal("wrong project was allowed to record a rejection")
	}
	saved, err = f.store.RecordDispatchRejection(f.ctx, repo, id, rejection)
	check(t, err)
	if !saved {
		t.Fatal("open deployment claim did not record its rejection")
	}
	validate(body, "test-runner", 403)
	saved, err = f.store.RecordDispatchRejection(f.ctx, repo, id, provider.DispatchRejectedByJobRules)
	check(t, err)
	if saved {
		t.Fatal("a later result overwrote the original rejection")
	}
	check(t, pgx.BeginFunc(f.ctx, f.db.Pool(), func(tx pgx.Tx) error {
		return f.store.CloseDispatch(f.ctx, tx, f.board.ID, id)
	}))
	validate(body, "test-runner", 403)
	got, claimed, err := f.store.ClaimedDispatch(f.ctx, repo, id)
	check(t, err)
	if !claimed || !reflect.DeepEqual(got.Request, req) || got.Rejection != rejection {
		t.Fatalf("closed operation lost its immutable claim: %+v claimed=%v", got, claimed)
	}

	// T10 can reuse the run while reserving its own operation and physical production target.
	_, err = f.db.Pool().Exec(f.ctx, `ALTER TABLE boards ADD COLUMN IF NOT EXISTS production_environment text`)
	check(t, err)
	_, err = f.db.Pool().Exec(f.ctx, `UPDATE boards SET production_environment='live/east' WHERE id=$1`, f.board.ID)
	check(t, err)
	production := provider.DeploymentRequest{OperationID: "publish-test", RunID: run.ID,
		CandidateRef: "refs/heads/preview/production/publish-test", CandidateSHA: run.CandidateSHA,
		Environment: "PROD", ArtifactID: "sha256:" + strings.Repeat("a", 64)}
	check(t, pgx.BeginFunc(f.ctx, f.db.Pool(), func(tx pgx.Tx) error {
		return f.store.RegisterDispatch(f.ctx, tx, f.board.ID, production)
	}))
	grantedProduction, err := f.store.ClaimDispatch(f.ctx, repo, production)
	check(t, err)
	if !grantedProduction {
		t.Fatal("shared guard rejected a registered production operation")
	}
	id = production.OperationID
	body.CandidateRef, body.Environment, body.ArtifactID = production.CandidateRef, "live/east", production.ArtifactID
	validate(body, "test-runner", 204)
	body.Environment = "PROD"
	validate(body, "test-runner", 403)
}

func TestPostgresRepeatedReportsAfterWorkerRestart(t *testing.T) {
	for _, final := range []domain.DeploymentStatus{domain.DeploymentSucceeded, domain.DeploymentFailed, domain.DeploymentCIFailed} {
		t.Run(string(final), func(t *testing.T) {
			f, ci, git := deploymentFixture(t)
			list := f.release("A", 3)
			f.card(list, "PAY-1", sha("b"), 0)
			f.queue(list, true)
			f.now = f.now.Add(10 * time.Second)
			run := f.buildNext(list)
			f.phase(1)
			op := run.Deployments[0].OperationID
			pipeline := f.run(run.ID).Deployments[0].Pipeline
			if pipeline == nil {
				t.Fatal("missing dispatched pipeline")
			}
			wake := func() {
				f.work = f.withProviders(f.repo, git, ci)
				check(t, pgx.BeginFunc(f.ctx, f.db.Pool(), func(tx pgx.Tx) error {
					return f.store.WakePipeline(f.ctx, tx, f.board.Repository.RepositoryID, pipeline.ID)
				}))
				f.now = f.now.Add(5 * time.Second)
				f.phase(3)
			}
			ci.reports[op] = domain.DeploymentAttempt{OperationID: op, Status: domain.DeploymentUnknown}
			for range 2 {
				wake()
				env := f.environments()[domain.EnvUAT]
				if ci.starts != 1 || env.State != domain.EnvironmentUnknown || env.Current != nil || env.Active == nil || env.Active.RunID != run.ID {
					t.Fatalf("unknown after restart: starts=%d env=%+v", ci.starts, env)
				}
			}
			wantStatus, wantEvent := domain.RunFailed, "deploy_failed"
			if final == domain.DeploymentSucceeded {
				f.success(ci, run)
				wantStatus, wantEvent = domain.RunSucceeded, "deploy_succeeded"
			} else {
				ci.reports[op] = domain.DeploymentAttempt{OperationID: op, Status: final}
			}
			for range 2 {
				wake()
				got, env := f.run(run.ID), f.environments()[domain.EnvUAT]
				if got.Status != wantStatus || got.Deployments[0].Status != final || env.Active != nil || ci.starts != 1 {
					t.Fatalf("result=%+v env=%+v starts=%d", got, env, ci.starts)
				}
				if final == domain.DeploymentSucceeded {
					if env.Current == nil || env.Current.RunID != run.ID || git.fixedWrites != 1 {
						t.Fatalf("current=%+v writes=%d", env.Current, git.fixedWrites)
					}
				} else if env.Current != nil || git.fixedWrites != 0 {
					t.Fatal("failed deployment published a version")
				}
				var events int
				check(t, f.db.Pool().QueryRow(f.ctx, `SELECT count(*) FROM deployment_webhook_events WHERE operation_id=$1 AND type=$2`, op, wantEvent).Scan(&events))
				if events != 1 {
					t.Fatalf("%s events=%d", wantEvent, events)
				}
			}
		})
	}
}
