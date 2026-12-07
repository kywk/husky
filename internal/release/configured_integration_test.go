package release

import (
	"net/http"
	"testing"
	"time"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/store"
)

func TestPublishConfiguredBatchUsesExactApprovalAndKeepsOtherAssignments(t *testing.T) {
	db := releaseDatabase(t)
	git := newReleaseGit(t)
	legacy := seedRelease(t, db, git, "")
	ledger := orchestration.NewStore(db.Pool())
	state := NewStore(db, ledger)
	api := releaseAPI(t, db, state)
	installReleaseTopology(t, db, legacy.boardID)
	var revision domain.Revision
	err := db.Pool().QueryRow(t.Context(), `SELECT lines_revision FROM boards WHERE id=$1`, legacy.boardID).Scan(&revision)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/boards/" + legacy.boardID + "/releases"
	input := map[string]any{"releaseKey": "scoped", "lineId": "formal", "stageId": "verify", "releaseStageId": "ship", "expectedRevision": revision - 1}
	assertCode := func(path string, input any, status int, expected string) {
		t.Helper()
		got := callRelease[map[string]any](t, api, http.MethodPost, path, input, status)
		if got["code"] != expected {
			t.Fatalf("expected %s, got %+v", expected, got)
		}
	}
	assertCode(path, input, http.StatusConflict, "revision_conflict")
	input["expectedRevision"] = revision
	callReleaseAs(t, api, "repo-reader", http.MethodPost, path, input, http.StatusForbidden)
	input["stageId"] = "ship"
	assertCode(path, input, http.StatusBadRequest, "invalid_release_scope")
	input["stageId"] = "verify"
	board := callRelease[domain.Board](t, api, http.MethodPost, path, input, http.StatusCreated)
	var list domain.List
	for _, item := range board.Lists {
		if item.ReleaseKey == "scoped" {
			list = item
			break
		}
	}
	if list.ReleaseScope == nil || list.ReleaseScope.LineID != "formal" || list.ReleaseScope.StageID != "verify" || list.ReleaseScope.ReleaseStageID != "ship" {
		t.Fatalf("incorrect scoped batch: %+v", list)
	}
	scoped := releaseFixture{boardID: legacy.boardID, workspaceID: legacy.workspaceID, listID: list.ID,
		selection: Selection{ArtifactID: legacy.selection.ArtifactID}, cards: []domain.CardSnapshot{legacy.cards[0]}}
	seedConfiguredReleaseProof(t, db, &scoped, list.Revision, git)

	candidatesPath := scoped.path("candidates")
	callReleaseAs(t, api, "workspace-only", http.MethodGet, candidatesPath, nil, http.StatusNotFound)
	view := callRelease[candidateView](t, api, http.MethodGet, candidatesPath, nil, http.StatusOK)
	if view.Current == nil || view.Current.Selection != scoped.selection || len(view.Candidates) != 1 {
		t.Fatalf("current batch proof lost: %+v", view)
	}
	assertCode(scoped.path("approvals"), legacy.selection, http.StatusConflict, "candidate_changed")
	wrongArtifact := Selection{RunID: scoped.selection.RunID, ArtifactID: "wrong-artifact"}
	assertCode(scoped.path("approvals"), wrongArtifact, http.StatusConflict, "uat_not_current")
	assertCode(scoped.path("publish"), PublishRequest{Selection: scoped.selection}, http.StatusConflict, "approval_required")

	approval := callRelease[Approval](t, api, http.MethodPost, scoped.path("approvals"), scoped.selection, http.StatusCreated)
	if approval.Batch == nil || approval.Batch.ConfigRevision != 2 || approval.Batch.TargetID != "verify" ||
		approval.Batch.ProductionTargetID != "production-green" || approval.SHA != git.candidate ||
		approval.Targets == nil || approval.Targets.Production == nil || approval.Targets.Production.CI.JobName() != "deploy_green" {
		t.Fatalf("approval scope was not pinned: %+v", approval)
	}
	request := PublishRequest{Selection: scoped.selection, ApprovalID: approval.ID}
	if _, err := db.Pool().Exec(t.Context(), `UPDATE cards SET sha=$2 WHERE id=$1`, scoped.cards[0].CardID, git.next); err != nil {
		t.Fatal(err)
	}
	assertCode(scoped.path("publish"), request, http.StatusConflict, "candidate_changed")
	if _, err := db.Pool().Exec(t.Context(), `UPDATE cards SET sha=$2 WHERE id=$1`, scoped.cards[0].CardID, scoped.cards[0].SHA); err != nil {
		t.Fatal(err)
	}
	work := callRelease[Publish](t, api, http.MethodPost, scoped.path("publish"), request, http.StatusAccepted)
	ci := &releaseCI{guard: ledger, attempts: map[string]domain.DeploymentAttempt{}, succeedOnFirst: true}
	worker := NewWorker(state, git, git.executor, ci, WorkerOptions{})
	runReleaseStep(t, worker)
	runReleaseStep(t, worker)
	runReleaseStep(t, worker)
	makePublishDue(t, db, work.ID)
	runReleaseStep(t, worker)
	runReleaseStep(t, worker)
	if len(ci.requests) != 1 {
		t.Fatalf("expected one scoped production deployment, got %d", len(ci.requests))
	}
	dispatch := ci.requests[0]
	if dispatch.TargetEnvironment != "prod-green" || dispatch.Environment != "prod-green" || dispatch.CandidateSHA != git.candidate ||
		dispatch.RunID != approval.RunID || dispatch.ArtifactID != approval.ArtifactID ||
		!dispatch.TargetConfig.Equal(approval.Targets.Production) {
		t.Fatalf("production deployment escaped approved scope: %+v", dispatch)
	}
	var notifyTarget, notifyEnvironment, notifySHA string
	err = db.Pool().QueryRow(t.Context(), `SELECT target_id, target_environment, payload->>'candidateSha'
		FROM deployment_webhook_events WHERE operation_id = $1 AND type = 'deploy_succeeded'`, dispatch.OperationID).
		Scan(&notifyTarget, &notifyEnvironment, &notifySHA)
	if err != nil || notifyTarget != approval.Batch.ProductionTargetID || notifyEnvironment != dispatch.TargetEnvironment || notifySHA != approval.SHA {
		t.Fatalf("notification escaped approved production scope: %q %q %q %v", notifyTarget, notifyEnvironment, notifySHA, err)
	}
	completed := callRelease[Publish](t, api, http.MethodPost, scoped.path("publish"), request, http.StatusAccepted)
	if completed.ID != work.ID || completed.Status != Succeeded || completed.MainSHA != git.candidate || git.main(t) != git.candidate {
		t.Fatalf("scoped release did not complete the same main fast-forward: %+v", completed)
	}
	archives := callRelease[[]Archive](t, api, http.MethodGet, "/api/v1/boards/"+scoped.boardID+"/archives", nil, http.StatusOK)
	if len(archives) != 1 || archives[0].Approval.Batch == nil || archives[0].Approval.Batch.ConfigRevision != 2 ||
		!archives[0].Approval.Targets.compatible(approval.Targets) ||
		archives[0].UATDeployment.Environment != "uat-formal" || archives[0].ProductionDeployment == nil ||
		archives[0].ProductionDeployment.Environment != "prod-green" || len(archives[0].Cards) != 1 ||
		archives[0].Cards[0] != scoped.cards[0] {
		t.Fatalf("archive lost scoped verification/production evidence: %+v", archives)
	}
	var kept, archived bool
	err = db.Pool().QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM deployment_line_assignments WHERE card_id=$1 AND release_list_id=$2),
		EXISTS (SELECT 1 FROM deployment_line_assignments WHERE card_id=$1 AND release_list_id=$3)`,
		scoped.cards[0].CardID, legacy.listID, scoped.listID).Scan(&kept, &archived)
	if err != nil || !kept || archived {
		t.Fatalf("archiving a scoped batch changed an independent placement: kept=%v still in batch=%v err=%v", kept, archived, err)
	}
}

func installReleaseTopology(t *testing.T, db *store.Store, boardID string) {
	t.Helper()
	if _, err := db.Pool().Exec(t.Context(), `
		INSERT INTO deployment_line_configs (board_id,revision,topology)
		SELECT board_id,2,jsonb_build_object(
		'lines',topology->'lines' || '[{"id":"formal","name":"正式","stages":[
		 {"id":"verify","name":"驗收","kind":"deploy","targetId":"verify"},
		 {"id":"ship","name":"發版","kind":"release","targetId":"production-green"}]}]'::jsonb,
		'targets',topology->'targets' || '[{"id":"verify","name":"驗收","environment":"uat-formal"},
		 {"id":"production-green","name":"正式綠槽","environment":"prod-green",
		  "ci":{"triggerMode":"approval_only","deploymentJob":"deploy_green","artifactPaths":["dist/release.json"]}}]'::jsonb)
		FROM deployment_line_configs WHERE board_id=$1 AND revision=1`, boardID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(t.Context(), `UPDATE boards SET lines_config_revision=2 WHERE id=$1`, boardID); err != nil {
		t.Fatal(err)
	}
}

func seedConfiguredReleaseProof(t *testing.T, db *store.Store, f *releaseFixture, revision domain.Revision, g releaseGit) {
	t.Helper()
	ctx := t.Context()
	if _, err := db.Pool().Exec(ctx, `INSERT INTO deployment_line_assignments (board_id,card_id,line_id,stage_id,release_list_id,position)
		VALUES ($1,$2,'formal','verify',$3,0)`, f.boardID, f.cards[0].CardID, f.listID); err != nil {
		t.Fatal(err)
	}
	snapshot := domain.RunSnapshot{ListRevision: revision, BaseSHA: g.base, Cards: f.cards}
	err := db.Pool().QueryRow(ctx, `INSERT INTO orchestration_runs
		(board_id,list_id,release_key,environment,target_environment,created_at,snapshot,base_ref,preview_ref,candidate_sha,status,
		 line_id,stage_id,target_id,config_revision,source_revision,artifact_id)
		VALUES ($1,$2,'scoped','uat-formal','uat-formal',clock_timestamp(),$3,'refs/heads/main',
		 'refs/heads/preview/line/scoped',$4,'succeeded','formal','verify','verify',2,1,$5) RETURNING id`,
		f.boardID, f.listID, snapshot, g.candidate, f.selection.ArtifactID).Scan(&f.selection.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `INSERT INTO orchestration_dispatches
		(operation_id,board_id,run_id,candidate_ref,candidate_sha,environment,target_environment,explicit_target,closed_at)
		SELECT 'scoped-uat',board_id,id,preview_ref,candidate_sha,environment,target_environment,true,clock_timestamp()
		FROM orchestration_runs WHERE id=$1`, f.selection.RunID); err != nil {
		t.Fatal(err)
	}
	proof := domain.DeploymentEvidence{Environment: "uat-formal", SHA: g.candidate, ArtifactID: f.selection.ArtifactID,
		Pipeline: domain.Pipeline{ID: "701"}, DeploymentID: "scoped-verified", DeployedAt: time.Now().UTC()}
	if _, err := db.Pool().Exec(ctx, `INSERT INTO orchestration_deployments
		(operation_id,status,started_at,finished_at,pipeline_id,deployment_id,evidence)
		VALUES ('scoped-uat','succeeded',clock_timestamp(),clock_timestamp(),$1,$2,$3)`, proof.Pipeline.ID, proof.DeploymentID, proof); err != nil {
		t.Fatal(err)
	}
}
