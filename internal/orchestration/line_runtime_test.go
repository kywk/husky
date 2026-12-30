package orchestration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/server"
)

func configureTestLines(f *fixture) {
	f.t.Helper()
	extendTestLines(f, `[{"id":"shared","name":"Shared","stages":[{"id":"test","name":"Test","kind":"deploy","targetId":"uat"}]},
		{"id":"internal","name":"Internal","stages":[{"id":"test","name":"Test","kind":"deploy","targetId":"qa"},
		{"id":"publish","name":"Publish","kind":"release","targetId":"live"}]}]`, `[
		{"id":"qa","name":"QA","environment":"qa/internal"},
		{"id":"east","name":"East","environment":"slot/east"},
		{"id":"west","name":"West","environment":"slot/west"},
		{"id":"live","name":"Live","environment":"live/internal"}]`)
}

func extendTestLines(f *fixture, lines, targets string) {
	f.t.Helper()
	check(f.t, pgx.BeginFunc(f.ctx, f.db.Pool(), func(tx pgx.Tx) error {
		if err := lockBoard(f.ctx, tx, f.board.ID); err != nil {
			return err
		}
		_, err := tx.Exec(f.ctx, `
			INSERT INTO deployment_line_configs(board_id, revision, topology)
			SELECT board_id, 2, jsonb_build_object('lines', (topology->'lines') || $2::jsonb,
			                                     'targets', (topology->'targets') || $3::jsonb)
			  FROM deployment_line_configs WHERE board_id = $1 AND revision = 1
		`, f.board.ID, lines, targets)
		if err != nil {
			return err
		}
		_, err = tx.Exec(f.ctx, `UPDATE boards SET lines_config_revision = 2, lines_revision = lines_revision + 1 WHERE id = $1`, f.board.ID)
		return err
	}))
}

func queueTestLine(f *fixture, line, cardID string) {
	f.t.Helper()
	check(f.t, pgx.BeginFunc(f.ctx, f.db.Pool(), func(tx pgx.Tx) error {
		if err := lockBoard(f.ctx, tx, f.board.ID); err != nil {
			return err
		}
		_, err := tx.Exec(f.ctx, `INSERT INTO deployment_line_assignments(board_id, card_id, line_id, stage_id, position)
			VALUES ($1,$2,$3,'test',0)`, f.board.ID, cardID, line)
		if err != nil {
			return err
		}
		_, err = tx.Exec(f.ctx, `SELECT queue_deployment_line_rebuild($1, $2, 'test', NULL, $3)`, f.board.ID, line, f.now)
		return err
	}))
}

type heldBuild struct {
	provider.GitExecutor
	cardID  string
	started chan struct{}
	resume  chan struct{}
}

func (h heldBuild) Build(ctx context.Context, repo domain.RepositoryID, ref string, snapshot domain.RunSnapshot,
	record func(domain.MergeStep) error) (string, error) {
	if len(snapshot.Cards) > 0 && snapshot.Cards[0].CardID == h.cardID {
		close(h.started)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-h.resume:
		}
	}
	return h.GitExecutor.Build(ctx, repo, ref, snapshot, record)
}

func TestPostgresDeploymentLinesShareLegacyTargetAndProgressIndependently(t *testing.T) {
	f, ci, git := deploymentFixture(t)
	configureTestLines(f)
	legacyList := f.release("legacy", 3)
	legacyCard := f.card(legacyList, "PAY-11", sha("b"), 0)
	local := f.list(domain.ListLocal)
	sharedCard := f.card(local, "PAY-12", sha("c"), 0)
	isolatedCard := f.card(local, "PAY-13", sha("d"), 1)
	f.queue(legacyList, true)
	f.now = f.now.Add(time.Second)
	queueTestLine(f, "shared", sharedCard)
	queueTestLine(f, "internal", isolatedCard)
	f.now = f.now.Add(10 * time.Second)

	build := heldBuild{GitExecutor: git, cardID: legacyCard, started: make(chan struct{}), resume: make(chan struct{})}
	f.work = f.withProviders(f.repo, build, ci)
	check(t, f.work.Schedule(f.ctx))
	legacy := f.runs()[0]
	f.now = f.now.Add(time.Microsecond)
	check(t, f.work.ScheduleLine(f.ctx))
	check(t, f.work.ScheduleLine(f.ctx))
	shared, err := f.store.TargetRuntime(f.ctx, f.board.ID, "uat")
	check(t, err)
	isolated, err := f.store.TargetRuntime(f.ctx, f.board.ID, "qa")
	check(t, err)
	if shared.Active == nil || shared.Active.RunID != legacy.ID || len(shared.Queue) != 1 || shared.Queue[0].LineID != "shared" ||
		isolated.Active == nil || isolated.Active.LineID != "internal" {
		t.Fatalf("shared %+v, isolated %+v", shared, isolated)
	}

	result := make(chan error, 1)
	go func() { result <- f.work.Step(f.ctx) }()
	select {
	case <-build.started:
	case err := <-result:
		t.Fatalf("legacy build did not start: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("legacy build was not claimed")
	}
	finished := false
	defer func() {
		if !finished {
			close(build.resume)
			<-result
		}
	}()
	f.phase(3)
	run := f.run(isolated.Active.RunID)
	if run.Status != domain.RunDeploying || run.CandidateSHA != sha("d") || len(run.Snapshot.Cards) != 1 ||
		run.ConfigurationRevision != 2 || run.Snapshot.Cards[0].CardID != isolatedCard {
		t.Fatalf("isolated target could not advance while legacy Git was blocked: %+v", run)
	}
	close(build.resume)
	check(t, <-result)
	finished = true
	f.phase(2)
	legacy = f.run(legacy.ID)
	f.now = f.now.Add(5 * time.Second)
	f.success(ci, legacy)
	f.phase(5)
	check(t, f.work.ScheduleLine(f.ctx))
	shared, err = f.store.TargetRuntime(f.ctx, f.board.ID, "uat")
	check(t, err)
	if shared.Active == nil || shared.Active.LineID != "shared" || shared.Current == nil || shared.Current.RunID != legacy.ID {
		t.Fatalf("shared queue did not preserve its legacy version while advancing: %+v", shared)
	}
}

func confirmedLineRun(f *fixture, ci *deploymentCI) domain.Run {
	t := f.t
	t.Helper()
	configureTestLines(f)
	cardID := f.card(f.list(domain.ListLocal), "PAY-14", sha("e"), 0)
	queueTestLine(f, "internal", cardID)
	f.now = f.now.Add(10 * time.Second)
	check(t, f.work.ScheduleLine(f.ctx))
	f.phase(3)
	view, err := f.store.TargetRuntime(f.ctx, f.board.ID, "qa")
	check(t, err)
	if view.Active == nil {
		t.Fatal("configured target was not dispatched")
	}
	sourceID := view.Active.RunID
	f.now = f.now.Add(5 * time.Second)
	artifact := "sha256:" + strings.Repeat("a", 64)
	recordLineEvidence(f, ci, sourceID, artifact)
	f.phase(2)
	source := f.run(sourceID)
	if source.Status != domain.RunSucceeded || source.ArtifactID != artifact || f.repo.refs[source.PreviewRef] != source.CandidateSHA {
		t.Fatalf("source candidate and Git pin: %+v", source)
	}
	return source
}

func TestPostgresDeploymentLineFanoutRetainsArtifactAndRetriesOneTarget(t *testing.T) {
	f, ci, _ := deploymentFixture(t)
	source := confirmedLineRun(f, ci)
	sourceID, artifact := source.ID, source.ArtifactID
	changeJob := func(job string) {
		t.Helper()
		check(t, pgx.BeginFunc(f.ctx, f.db.Pool(), func(tx pgx.Tx) error {
			_, err := tx.Exec(f.ctx, `
				INSERT INTO deployment_line_configs (board_id, revision, topology)
				SELECT b.id, c.revision + 1, jsonb_set(c.topology, '{targets}', (
				    SELECT jsonb_agg(CASE WHEN target->>'id' IN ('east', 'west') THEN target || jsonb_build_object(
				        'ci', jsonb_build_object('triggerMode', 'manual', 'deploymentJob', $2::text,
				                                 'artifactPaths', jsonb_build_array('dist/app'))) ELSE target END ORDER BY ordinal)
				    FROM jsonb_array_elements(c.topology->'targets') WITH ORDINALITY AS t(target, ordinal)
				)) FROM boards b JOIN deployment_line_configs c ON (c.board_id, c.revision) = (b.id, b.lines_config_revision)
				WHERE b.id = $1
			`, f.board.ID, job)
			if err != nil {
				return err
			}
			_, err = tx.Exec(f.ctx, `UPDATE boards SET lines_revision = lines_revision + 1,
				lines_config_revision = lines_config_revision + 1 WHERE id = $1`, f.board.ID)
			return err
		}))
	}
	const pinnedJob = "deploy: verified"
	changeJob(pinnedJob)
	var revision domain.Revision
	check(t, f.db.Pool().QueryRow(f.ctx, `SELECT lines_revision FROM boards WHERE id = $1`, f.board.ID).Scan(&revision))
	_, err := f.store.fanout(f.ctx, f.board.ID, sourceID, fanoutRequest{ExpectedRevision: revision, TargetIDs: []string{"east", "live"}}, f.now)
	if !errors.Is(err, errReleaseTarget) {
		t.Fatalf("formal release target accepted: %v", err)
	}
	request := fanoutRequest{ExpectedRevision: revision, TargetIDs: []string{"east", "west"}}
	requested, err := f.store.fanout(f.ctx, f.board.ID, sourceID, request, f.now)
	check(t, err)
	duplicate, err := f.store.fanout(f.ctx, f.board.ID, sourceID, request, f.now)
	check(t, err)
	for i, run := range requested {
		if run.ID != duplicate[i].ID || run.Status != domain.RunQueued || run.CandidateSHA != source.CandidateSHA ||
			run.CandidateID != source.ID || run.ArtifactID != artifact || run.Snapshot.Cards[0].SHA != source.Snapshot.Cards[0].SHA ||
			run.TargetConfig == nil || run.TargetConfig.CI.JobName() != pinnedJob || run.TargetConfig.CI.TriggerMode != domain.TriggerManual ||
			run.TargetConfig.ConfigurationRevision == source.TargetConfig.ConfigurationRevision ||
			run.TargetConfig.SuccessRef != run.SuccessRef {
			t.Fatalf("fan-out recomposed the candidate or did not deduplicate: %+v", run)
		}
	}
	east, west := requested[0].ID, requested[1].ID
	changeJob("deploy: updated")
	check(t, f.work.ScheduleLine(f.ctx))
	check(t, f.work.ScheduleLine(f.ctx))
	f.phase(4)
	f.now = f.now.Add(5 * time.Second)
	recordLineEvidence(f, ci, east, artifact)
	failed := f.run(west).Deployments[0]
	ci.reports[failed.OperationID] = domain.DeploymentAttempt{OperationID: failed.OperationID, Status: domain.DeploymentCIFailed}
	f.phase(3)
	if f.run(east).Status != domain.RunSucceeded || f.run(west).Status != domain.RunFailed || ci.starts != 3 {
		t.Fatalf("unexpected outcomes east=%+v, west=%+v, starts=%d", f.run(east), f.run(west), ci.starts)
	}
	check(t, f.store.RetryRun(f.ctx, f.board.ID, west, f.now))
	check(t, f.work.ScheduleLine(f.ctx))
	f.phase(2)
	retried := f.run(west)
	claim, claimed, err := f.store.ClaimedDispatch(f.ctx, f.board.Repository.RepositoryID, retried.Deployments[1].OperationID)
	check(t, err)
	if !claimed || !claim.Request.TargetConfig.Equal(requested[1].TargetConfig) || claim.Request.ArtifactID != artifact {
		t.Fatalf("retry changed the frozen deployment request: %+v", claim)
	}
	f.now = f.now.Add(5 * time.Second)
	wrongArtifact := "sha256:" + strings.Repeat("b", 64)
	recordLineEvidence(f, ci, west, wrongArtifact)
	f.phase(1)
	if run := f.run(west); run.Status != domain.RunAwaitingReconciliation || len(run.Deployments) != 2 {
		t.Fatalf("mismatched artifact was treated as confirmed: %+v", run)
	}
	var eventCount int
	check(t, f.db.Pool().QueryRow(f.ctx, `SELECT count(*) FROM deployment_webhook_events WHERE run_id = $1`, west).Scan(&eventCount))
	if eventCount != 1 {
		t.Fatalf("configured target has %d events while awaiting evidence, want only its first failed attempt", eventCount)
	}
	check(t, f.store.RetryRun(f.ctx, f.board.ID, west, f.now))
	f.work = f.withProviders(f.repo, &deploymentGit{testGit: f.git}, ci)
	f.phase(1)
	if ci.starts != 4 {
		t.Fatalf("worker recovery resent an uncertain operation: %d starts", ci.starts)
	}
	f.now = f.now.Add(5 * time.Second)
	recordLineEvidence(f, ci, west, artifact)
	f.phase(2)
	for _, targetID := range []string{"east", "west"} {
		view, err := f.store.TargetRuntime(f.ctx, f.board.ID, targetID)
		check(t, err)
		if view.Current == nil || view.Current.CandidateID != source.ID || view.Current.ArtifactID != artifact || view.Active != nil {
			t.Fatalf("target %s did not retain its confirmed result: %+v", targetID, view)
		}
	}
	if len(f.run(sourceID).Deployments) != 1 || len(f.run(east).Deployments) != 1 || len(f.run(west).Deployments) != 2 {
		t.Fatal("retry did work on another target")
	}
	for _, want := range []struct {
		runID, targetID, eventType string
		attempt                    int
	}{
		{east, "east", "deploy_succeeded", 0},
		{west, "west", "deploy_failed", 0},
		{west, "west", "deploy_succeeded", 1},
	} {
		run := f.run(want.runID)
		attempt := run.Deployments[want.attempt]
		var boardID, workspaceID, targetID, targetEnvironment, runID, eventType, detail string
		check(t, f.db.Pool().QueryRow(f.ctx, `
			SELECT board_id, payload->>'workspaceId', target_id, target_environment, run_id, type,
			       COALESCE(payload->>'candidateSha', payload->>'status')
			FROM deployment_webhook_events WHERE operation_id = $1`, attempt.OperationID).
			Scan(&boardID, &workspaceID, &targetID, &targetEnvironment, &runID, &eventType, &detail))
		wantDetail := run.CandidateSHA
		if want.eventType == "deploy_failed" {
			wantDetail = string(attempt.Status)
		}
		if boardID != f.board.ID || workspaceID != f.board.WorkspaceID || targetID != want.targetID ||
			targetEnvironment != run.TargetEnvironment || runID != want.runID || eventType != want.eventType || detail != wantDetail {
			t.Fatalf("unexpected configured deployment event for %s: %s/%s/%s/%s/%s %s %s",
				attempt.OperationID, workspaceID, boardID, targetID, targetEnvironment, runID, eventType, detail)
		}
	}
}

type namedDeploymentIdentity struct{}

func (namedDeploymentIdentity) Authenticate(r *http.Request) (domain.Subject, error) {
	if r.Header.Get("Authorization") == "Bearer named-deployer" {
		return domain.Subject{ID: "named-deployer"}, nil
	}
	return domain.Subject{}, server.ErrUnauthenticated
}

func TestPostgresNamedDeploymentCommands(t *testing.T) {
	f, ci, _ := deploymentFixture(t)
	source := confirmedLineRun(f, ci)
	var revision domain.Revision
	check(t, f.db.Pool().QueryRow(f.ctx, `SELECT lines_revision FROM boards WHERE id=$1`, f.board.ID).Scan(&revision))
	api, err := server.New(f.db, server.Options{Identity: namedDeploymentIdentity{}, NamedUsersAreGlobalAdmins: true})
	check(t, err)
	RegisterRoutes(api, f.store, nil)
	call := func(method, path string, body any, want int) []byte {
		t.Helper()
		payload, err := json.Marshal(body)
		check(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer named-deployer")
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d, want %d, body %s", method, path, rec.Code, want, rec.Body)
		}
		return rec.Body.Bytes()
	}
	base := "/api/v1/boards/" + f.board.ID + "/deployment-lines"
	deployPath := base + "/candidates/" + source.ID + "/deployments"
	call(http.MethodPost, deployPath, fanoutRequest{ExpectedRevision: revision, TargetIDs: []string{"live"}}, http.StatusConflict)
	deployed := call(http.MethodPost, deployPath, fanoutRequest{ExpectedRevision: revision, TargetIDs: []string{"east"}}, http.StatusAccepted)
	var result struct {
		Runs []domain.Run `json:"runs"`
	}
	check(t, json.Unmarshal(deployed, &result))
	if len(result.Runs) != 1 || result.Runs[0].CandidateID != source.ID || result.Runs[0].ArtifactID != source.ArtifactID {
		t.Fatalf("deployment receipt: %+v", result)
	}
	runID := result.Runs[0].ID
	call(http.MethodGet, base+"/runs/"+runID, nil, http.StatusOK)
	call(http.MethodPost, base+"/runs/"+runID+"/retry", nil, http.StatusAccepted)
	call(http.MethodPost, "/api/v1/runs/"+runID+"/retry", nil, http.StatusAccepted)
}

func recordLineEvidence(f *fixture, ci *deploymentCI, runID, artifact string) {
	f.t.Helper()
	run := f.run(runID)
	attempt := run.Deployments[len(run.Deployments)-1]
	if attempt.Pipeline == nil {
		f.t.Fatalf("pipeline missing: %+v", attempt)
	}
	ci.reports[attempt.OperationID] = domain.DeploymentAttempt{OperationID: attempt.OperationID,
		Status: domain.DeploymentSucceeded, Evidence: &domain.DeploymentEvidence{
			Environment: run.Environment, SHA: run.CandidateSHA, ArtifactID: artifact, Pipeline: *attempt.Pipeline,
			DeploymentID: "deploy-" + attempt.OperationID, DeployedAt: f.now,
		}}
}

func TestPostgresListLineRunsFilters(t *testing.T) {
	f, ci, _ := deploymentFixture(t)
	run := confirmedLineRun(f, ci)
	count := func(filter LineRunFilter) int {
		t.Helper()
		runs, err := f.store.ListLineRuns(f.ctx, f.board.ID, filter)
		check(t, err)
		return len(runs)
	}
	for name, tc := range map[string]struct {
		filter LineRunFilter
		want   int
	}{
		"未篩選":   {LineRunFilter{}, 1},
		"路線與階段": {LineRunFilter{LineID: "internal", StageID: "test"}, 1},
		"目標":    {LineRunFilter{TargetID: "qa"}, 1},
		"其他路線":  {LineRunFilter{LineID: "shared"}, 0},
		"其他目標":  {LineRunFilter{TargetID: "live"}, 0},
		"未知卡片":  {LineRunFilter{CardID: "00000000-0000-0000-0000-000000000000"}, 0},
	} {
		if got := count(tc.filter); got != tc.want {
			t.Errorf("%s：%d 筆，預期 %d", name, got, tc.want)
		}
	}
	runs, err := f.store.ListLineRuns(f.ctx, f.board.ID, LineRunFilter{})
	check(t, err)
	if len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("runs: %+v", runs)
	}
	if _, err := f.store.ListLineRuns(f.ctx, "not-a-uuid", LineRunFilter{}); err == nil {
		t.Fatal("invalid board accepted")
	}
}
