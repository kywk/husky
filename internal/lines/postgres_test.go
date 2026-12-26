package lines_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/application"
	"husky/internal/domain"
	"husky/internal/lines"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

func TestDeploymentLinesPostgres(t *testing.T) {
	ctx, db := lineTestStore(t)
	b := newBoard(t, ctx, db, "77")
	other := newBoard(t, ctx, db, "78")
	api, err := server.New(db, server.Options{
		DevelopmentAdminEnabled: true, DevelopmentAdminToken: "dl1-admin",
		Identity: lineIdentity{}, Authorization: lineAuthorization{},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUSKY_RUNNER_TOKEN_REFS", "")
	if err := application.RegisterRoutes(api, db); err != nil {
		t.Fatal(err)
	}
	boardPath := "/api/v1/boards/" + b.ID
	path := boardPath + "/lines"
	const admin = "dl1-admin"
	read := func() lines.View {
		return call[lines.View](t, api, http.MethodGet, path, admin, nil, http.StatusOK)
	}
	call[any](t, api, http.MethodGet, path, "", nil, http.StatusUnauthorized)
	call[any](t, api, http.MethodGet, "/api/v1/boards/"+other.ID+"/lines", "member", nil, http.StatusNotFound)
	initial := read()
	if initial.Revision != 1 || initial.ConfigRevision != 1 || initial.LocalListID == "" || len(initial.Lines) != 1 ||
		len(initial.Targets) != 3 || initial.Assignments == nil || initial.ReleaseBatches == nil ||
		initial.Lines[0].Stages[0].UpstreamTargetID != "sit" {
		t.Fatalf("new board lacks default topology: %+v", initial)
	}
	conditional := func(tag, bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("If-None-Match", tag)
		result := httptest.NewRecorder()
		api.ServeHTTP(result, req)
		return result
	}
	tag := conditional("", admin).Header().Get("ETag")
	if same := conditional(tag, admin); tag == "" || same.Code != http.StatusNotModified || same.Body.Len() != 0 {
		t.Fatalf("unchanged lines with tag %q: status %d, %d body bytes", tag, same.Code, same.Body.Len())
	}
	if denied := conditional(tag, "wrong-token"); denied.Code != http.StatusUnauthorized {
		t.Fatalf("a matching tag must not bypass authentication: status %d", denied.Code)
	}
	legacyBoard := call[domain.Board](t, api, http.MethodPost, boardPath+"/releases", admin,
		map[string]string{"releaseKey": "20261219"}, http.StatusCreated)
	legacyBatch := legacyBoard.Lists[3].ID
	if changed := conditional(tag, admin); changed.Code != http.StatusOK || changed.Header().Get("ETag") == tag {
		t.Fatalf("changed lines kept tag %q: status %d", tag, changed.Code)
	}
	withBatch := read()
	if !slices.ContainsFunc(withBatch.ReleaseBatches, func(batch lines.ReleaseBatch) bool {
		return batch.ID == legacyBatch && batch.LineID == "default" && batch.StageID == "uat" && batch.ReleaseStageID == "release"
	}) {
		t.Fatalf("missing legacy batch: %+v", withBatch.ReleaseBatches)
	}
	settings := withBatch.Topology
	settings.Lines = append(settings.Lines, lines.Line{ID: "internal", Name: "內測", Stages: []lines.Stage{
		{ID: "qa", Name: "QA", Kind: "deploy", TargetID: "qa"},
		{ID: "review", Name: "待審", Kind: "tracking"},
		{ID: "publish", Name: "發版", Kind: "release"},
	}})
	settings.Targets = append(settings.Targets, lines.Target{ID: "qa", Name: "QA", Environment: "qa/internal", SuccessBranch: "deploy/qa"})
	put := func(revision domain.Revision, topology lines.Topology) configUpdate {
		return configUpdate{ExpectedRevision: revision, Topology: topology}
	}
	call[any](t, api, http.MethodPut, path, "member", put(withBatch.Revision, settings), http.StatusForbidden)
	wrongBranch := settings
	wrongBranch.Targets = slices.Clone(settings.Targets)
	wrongBranch.Targets[len(wrongBranch.Targets)-1].SuccessBranch = "ticket/LINE-1"
	call[any](t, api, http.MethodPut, path, admin, put(withBatch.Revision, wrongBranch), http.StatusBadRequest)
	view := call[lines.View](t, api, http.MethodPut, path, admin, put(withBatch.Revision, settings), http.StatusOK)
	if view.ConfigRevision != 2 || view.Revision <= withBatch.Revision || view.Targets[len(view.Targets)-1].SuccessBranch != "deploy/qa" {
		t.Fatalf("expected a new config snapshot: %+v", view)
	}
	var customBatch string
	if err := pgx.BeginFunc(ctx, db.Pool(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO board_lists (board_id, kind, position, release_key)
			VALUES ($1, 'release', 4, 'internal-1') RETURNING id::text`, b.ID).Scan(&customBatch); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE deployment_line_release_batches SET line_id='internal', stage_id='qa', release_stage_id='publish'
			WHERE (board_id,list_id) = ($1,$2)`, b.ID, customBatch)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	binding, err := db.BindingByBoard(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	finishSync(t, ctx, db, binding, nil) // Complete the initial scan before sending pushes.
	const branch = "refs/heads/ticket/LINE-1"
	push := func(id, sha string) {
		t.Helper()
		err := db.EnqueueGitLabEvent(ctx, binding.Connection.ID, provider.Event{
			Kind: provider.EventBranchPush, ID: id, Repository: b.Repository.RepositoryID, Ref: branch,
		})
		if err != nil {
			t.Fatal(err)
		}
		finishSync(t, ctx, db, binding, []store.GitLabBranchChange{{Ref: branch, SHA: sha, TicketKey: "LINE-1"}})
	}
	push("first", "first-sha")
	var cardID string
	if err := db.Pool().QueryRow(ctx, `SELECT id::text FROM cards WHERE board_id=$1 AND list_id=$2 AND branch_ref=$3`,
		b.ID, initial.LocalListID, branch).Scan(&cardID); err != nil {
		t.Fatal(err)
	}
	view = read()
	dev := lines.Destination{LineID: "default", StageID: "dev"}
	qa := lines.Destination{LineID: "internal", StageID: "qa", ReleaseListID: customBatch}
	wrongBatch := lines.Destination{LineID: "internal", StageID: "qa", ReleaseListID: legacyBatch}
	patch := path + "/assignments"
	add := change{ExpectedRevision: view.Revision, Operation: "add", CardID: cardID, Destinations: []lines.Destination{dev, qa}}
	call[any](t, api, http.MethodPatch, patch, "member", add, http.StatusForbidden)
	invalid := add
	invalid.Destinations = []lines.Destination{dev, wrongBatch}
	call[any](t, api, http.MethodPatch, patch, admin, invalid, http.StatusBadRequest)
	if after := read(); len(after.Assignments) != 0 || after.Revision != view.Revision {
		t.Fatalf("a rejected bulk change partially applied: %+v", after)
	}
	view = call[lines.View](t, api, http.MethodPatch, patch, admin, add, http.StatusOK)
	if len(view.Assignments) != 2 || view.Revision <= add.ExpectedRevision || view.ConfigRevision != 2 {
		t.Fatalf("multi-destination assignment did not apply: %+v", view)
	}
	stale := call[conflict](t, api, http.MethodPatch, patch, admin, add, http.StatusConflict)
	if stale.Code != "revision_conflict" || stale.CurrentRevision != view.Revision {
		t.Fatalf("unexpected CAS response: %+v", stale)
	}
	add.ExpectedRevision = view.Revision
	if again := call[lines.View](t, api, http.MethodPatch, patch, admin, add, http.StatusOK); again.Revision != view.Revision {
		t.Fatalf("repeated add advanced the revision: %+v", again)
	}
	var physical string
	if err := db.Pool().QueryRow(ctx, `SELECT list_id::text FROM cards WHERE id=$1`, cardID).Scan(&physical); err != nil || physical != legacyBoard.Lists[1].ID {
		t.Fatalf("default assignment did not move into legacy DEV: %q, %v", physical, err)
	}
	var activeRun string
	if err := db.Pool().QueryRow(ctx, `INSERT INTO orchestration_runs (board_id, list_id, release_key, environment, created_at,
		snapshot, base_ref, preview_ref, status) VALUES ($1,$2,'','DEV',now(),'{"listRevision":1,"baseSha":"base","cards":[]}',
		'refs/heads/main','refs/heads/preview/dev/dl1','blocked') RETURNING id::text`, b.ID, physical).Scan(&activeRun); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `DELETE FROM deployment_line_rebuild_intents WHERE board_id=$1`, b.ID); err != nil {
		t.Fatal(err)
	}
	push("next", "next-sha")
	view = read()
	assertIntent(t, ctx, db, b.ID, dev, "dev", view.ConfigRevision, view.Revision)
	assertIntent(t, ctx, db, b.ID, qa, "qa", view.ConfigRevision, view.Revision)
	var sha string
	var hasLegacyIntent bool
	if err := db.Pool().QueryRow(ctx, `SELECT sha, EXISTS (SELECT 1 FROM rebuild_intents WHERE list_id=$2)
		FROM cards WHERE id=$1`, cardID, physical).Scan(&sha, &hasLegacyIntent); err != nil || sha != "next-sha" || !hasLegacyIntent {
		t.Fatalf("push lost legacy scheduling or SHA: %q, %v, %v", sha, hasLegacyIntent, err)
	}
	modified := view.Topology
	modified.Targets = slices.Clone(modified.Targets)
	modified.Targets[len(modified.Targets)-1].Environment = "qa/new"
	view = call[lines.View](t, api, http.MethodPut, path, admin, put(view.Revision, modified), http.StatusOK)
	assertIntent(t, ctx, db, b.ID, qa, "qa", 3, view.Revision)
	var pinned domain.Revision
	var pinnedEnvironment string
	if err := db.Pool().QueryRow(ctx, `SELECT r.config_revision, target->>'environment' FROM orchestration_runs r
		JOIN deployment_line_configs c ON (c.board_id,c.revision)=(r.board_id,r.config_revision)
		CROSS JOIN LATERAL jsonb_array_elements(c.topology->'targets') target
		WHERE r.id=$1 AND target->>'id'='qa'`, activeRun).Scan(&pinned, &pinnedEnvironment); err != nil || pinned != 2 || pinnedEnvironment != "qa/internal" {
		t.Fatalf("existing run lost its pinned topology: %d, %q, %v", pinned, pinnedEnvironment, err)
	}
	withoutQA := view.Topology
	withoutQA.Lines = slices.Clone(withoutQA.Lines)
	withoutQA.Lines[1].Stages = withoutQA.Lines[1].Stages[1:]
	if got := call[conflict](t, api, http.MethodPut, path, admin, put(view.Revision, withoutQA), http.StatusConflict); got.Code != "stage_in_use" {
		t.Fatalf("unexpected occupied-stage response: %+v", got)
	}
	position := slices.IndexFunc(view.Assignments, func(a lines.Assignment) bool { return a.Destination == qa })
	if position < 0 {
		t.Fatalf("missing internal batch assignment: %+v", view.Assignments)
	}
	internal := view.Assignments[position]
	view = call[lines.View](t, api, http.MethodPatch, patch, admin, change{
		ExpectedRevision: view.Revision, Operation: "move", CardID: cardID, AssignmentID: internal.ID,
		Destinations: []lines.Destination{},
	}, http.StatusOK)
	if len(view.Assignments) != 1 || view.Assignments[0].Destination != dev {
		t.Fatalf("move removed unrelated placements: %+v", view.Assignments)
	}
	assertIntent(t, ctx, db, b.ID, qa, "qa", 3, view.Revision)
	legacyBoard = call[domain.Board](t, api, http.MethodGet, boardPath, admin, nil, http.StatusOK)
	oldMove := domain.MoveCard{ExpectedRevision: legacyBoard.Revision, DestinationListID: legacyBatch}
	call[domain.Board](t, api, http.MethodPatch, boardPath+"/cards/"+cardID, admin, oldMove, http.StatusOK)
	view = read()
	if len(view.Assignments) != 1 || view.Assignments[0].ReleaseListID != legacyBatch {
		t.Fatalf("legacy move was not projected into default UAT: %+v", view.Assignments)
	}
}

func TestDeploymentLineStageDeletionPostgres(t *testing.T) {
	ctx, db := lineTestStore(t)
	b := newBoard(t, ctx, db, "79")
	const admin = "cc04-admin"
	api, err := server.New(db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: admin})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUSKY_RUNNER_TOKEN_REFS", "")
	if err := application.RegisterRoutes(api, db); err != nil {
		t.Fatal(err)
	}
	boardPath := "/api/v1/boards/" + b.ID
	path := boardPath + "/lines"
	read := func() lines.View {
		return call[lines.View](t, api, http.MethodGet, path, admin, nil, http.StatusOK)
	}
	view := read()
	withTrial := view.Topology
	withTrial.Lines = append(withTrial.Lines, lines.Line{ID: "trial", Name: "試行", Stages: []lines.Stage{
		{ID: "collect", Name: "收件", Kind: "tracking"}, {ID: "verify", Name: "整合測試", Kind: "deploy", TargetID: "sit"},
		{ID: "publish", Name: "正式發版", Kind: "release"},
	}})
	view = call[lines.View](t, api, http.MethodPut, path, admin, configUpdate{view.Revision, withTrial}, http.StatusOK)
	withoutStage := func(lineID, stageID string) lines.Topology {
		topology := view.Topology
		topology.Lines = slices.Clone(topology.Lines)
		for i, line := range topology.Lines {
			if line.ID == lineID {
				topology.Lines[i].Stages = slices.DeleteFunc(slices.Clone(line.Stages), func(stage lines.Stage) bool { return stage.ID == stageID })
			}
		}
		return topology
	}
	removed := withoutStage("trial", "verify")
	view = call[lines.View](t, api, http.MethodPut, path, admin, configUpdate{view.Revision, removed}, http.StatusOK)
	if !slices.ContainsFunc(view.Targets, func(target lines.Target) bool { return target.ID == "sit" }) {
		t.Fatal("deleting a stage removed its physical target")
	}
	call[any](t, api, http.MethodGet, boardPath+"/deployment-lines/targets/sit/runtime", admin, nil, http.StatusOK)
	releasePath := boardPath + "/releases"
	withoutLegacyRelease := withoutStage("default", "release")
	view = call[lines.View](t, api, http.MethodPut, path, admin, configUpdate{view.Revision, withoutLegacyRelease}, http.StatusOK)
	unbound := call[conflict](t, api, http.MethodPost, releasePath, admin, map[string]string{"releaseKey": "legacy-1"}, http.StatusBadRequest)
	if unbound.Code != "invalid_release_scope" {
		t.Fatalf("creating a legacy batch without its release stage returned %+v", unbound)
	}
	view = call[lines.View](t, api, http.MethodPut, path, admin, configUpdate{view.Revision, withTrial}, http.StatusOK)
	call[domain.Board](t, api, http.MethodPost, releasePath, admin, map[string]string{"releaseKey": "legacy-1"}, http.StatusCreated)
	view = read()
	call[domain.Board](t, api, http.MethodPost, releasePath, admin, map[string]any{
		"releaseKey": "trial-1", "lineId": "trial", "stageId": "verify", "releaseStageId": "publish", "expectedRevision": view.Revision,
	}, http.StatusCreated)
	view = read()
	for _, pair := range [][2]string{{"default", "uat"}, {"default", "release"}, {"trial", "verify"}, {"trial", "publish"}} {
		got := call[conflict](t, api, http.MethodPut, path, admin,
			configUpdate{view.Revision, withoutStage(pair[0], pair[1])}, http.StatusConflict)
		if got.Code != "stage_in_use" {
			t.Fatalf("removing %v returned %+v", pair, got)
		}
	}
	if read().Revision != view.Revision {
		t.Fatal("a rejected configuration changed the revision")
	}
}

type configUpdate struct {
	ExpectedRevision domain.Revision `json:"expectedRevision"`
	lines.Topology
}

type change struct {
	ExpectedRevision domain.Revision     `json:"expectedRevision"`
	Operation        string              `json:"operation"`
	CardID           string              `json:"cardId"`
	AssignmentID     string              `json:"assignmentId,omitempty"`
	Destinations     []lines.Destination `json:"destinations"`
}

type conflict struct {
	Code            string          `json:"code"`
	CurrentRevision domain.Revision `json:"currentRevision"`
}

type lineIdentity struct{}

func (lineIdentity) Authenticate(r *http.Request) (domain.Subject, error) {
	if r.Header.Get("Authorization") != "Bearer member" {
		return domain.Subject{}, server.ErrUnauthenticated
	}
	return domain.Subject{ID: "member"}, nil
}

type lineAuthorization struct{}

func (lineAuthorization) IsWorkspaceMember(context.Context, domain.Subject, string) (bool, error) {
	return true, nil
}

func (lineAuthorization) CanReadRepository(_ context.Context, _ domain.Subject, _ string, repo domain.RepositoryID) (bool, error) {
	return repo.ProjectID == "77", nil
}

func (lineAuthorization) CanMoveCard(_ context.Context, _ domain.Subject, scope provider.CardMoveScope) (bool, error) {
	return scope.ToLineID == "default", nil
}

func finishSync(t *testing.T, ctx context.Context, db *store.Store, binding store.Binding, changes []store.GitLabBranchChange) {
	t.Helper()
	work, err := db.ClaimGitLabSync(ctx, binding, false, time.Minute)
	if err != nil || work == nil {
		t.Fatalf("claim branch sync: %+v, %v", work, err)
	}
	if work.Event.Kind == "" {
		if err := db.SaveGitLabScanPage(ctx, work, provider.BranchPage{}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishGitLabScan(ctx, *work, store.GitLabScanVerification{}); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := db.FinishGitLabSync(ctx, *work, changes, nil); err != nil {
		t.Fatal(err)
	}
}

func assertIntent(t *testing.T, ctx context.Context, db *store.Store, boardID string, d lines.Destination, target string, config, source domain.Revision) {
	t.Helper()
	var gotTarget string
	var gotConfig, gotSource domain.Revision
	err := db.Pool().QueryRow(ctx, `SELECT target_id, config_revision, source_revision FROM deployment_line_rebuild_intents
		WHERE board_id=$1 AND line_id=$2 AND stage_id=$3 AND release_list_id IS NOT DISTINCT FROM NULLIF($4, '')::uuid`,
		boardID, d.LineID, d.StageID, d.ReleaseListID).Scan(&gotTarget, &gotConfig, &gotSource)
	if err != nil || gotTarget != target || gotConfig != config || gotSource != source {
		t.Fatalf("intent %v = (%q, %d, %d), want (%q, %d, %d), error: %v", d, gotTarget, gotConfig, gotSource, target, config, source, err)
	}
}

func call[T any](t *testing.T, api http.Handler, method, path, bearer string, body any, want int) T {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	result := httptest.NewRecorder()
	api.ServeHTTP(result, req)
	if result.Code != want {
		t.Fatalf("%s %s: status %d, want %d, body %s", method, path, result.Code, want, result.Body)
	}
	var value T
	if err := json.Unmarshal(result.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func lineTestStore(t *testing.T) (context.Context, *store.Store) {
	t.Helper()
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL to run deployment-line PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	schema := fmt.Sprintf("husky_lines_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := store.Open(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return ctx, db
}

func newBoard(t *testing.T, ctx context.Context, db *store.Store, project string) store.Board {
	t.Helper()
	workspace, err := db.CreateWorkspace(ctx, "Workspace "+project)
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.CreateBoard(ctx, workspace.ID, "Board "+project, store.GitLabBinding{
		BaseURL: "https://gitlab.example.test", ProjectID: project, CredentialRef: "env:TEST_GITLAB_TOKEN",
	}, store.SettingsPatch{})
	if err != nil {
		t.Fatal(err)
	}
	return b
}
