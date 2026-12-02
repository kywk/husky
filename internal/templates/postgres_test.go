package templates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/lines"
	"husky/internal/server"
	"husky/internal/store"
)

func TestPostgresWorkspaceTemplates(t *testing.T) {
	ctx, db := testStore(t)
	workspace, err := db.CreateWorkspace(ctx, "Platform")
	if err != nil {
		t.Fatal(err)
	}
	outlier, err := db.CreateWorkspace(ctx, "Other workspace")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Pool().Exec(ctx, `INSERT INTO workspace_memberships (workspace_id, subject_id, role)
		VALUES ($1,'alice','admin'), ($1,'reader','member'), ($1,'hidden-admin','admin'), ($2,'bob','admin')`, workspace.ID, outlier.ID)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(db, server.Options{
		Identity: testIdentity{}, DevelopmentAdminEnabled: true, DevelopmentAdminToken: "test-admin",
		Authorization: server.MembershipAuthorization{
			Store: db,
			ReadRepo: func(_ context.Context, subject domain.Subject, _ string, _ domain.RepositoryID) (bool, error) {
				return subject.ID != "hidden-admin", nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(srv, db)
	lines.RegisterRoutes(srv, db)
	const base = "/api/v1"
	workspacePath := base + "/workspaces/" + workspace.ID
	otherPath := base + "/workspaces/" + outlier.ID
	templatesPath := workspacePath + "/deployment-templates"
	oldBase, oldPattern, scanInterval := "legacy/base", "legacy/*", 45
	first, err := db.CreateBoard(ctx, workspace.ID, "Existing service", gitlabBinding("1"), store.SettingsPatch{
		BaseBranch: &oldBase, TicketBranchPattern: &oldPattern, ScanIntervalSeconds: &scanInterval,
	})
	if err != nil {
		t.Fatal(err)
	}
	firstPath := base + "/boards/" + first.ID
	firstStatePath := firstPath + "/deployment-template"
	initial := apiCall[boardState](t, srv, http.MethodGet, firstStatePath, "alice", nil, 200)
	if initial.Source != nil {
		t.Fatalf("existing repo already has a template: %+v", initial)
	}
	apiCall[errorCode](t, srv, http.MethodGet, templatesPath, "", nil, 401)
	apiCall[errorCode](t, srv, http.MethodGet, templatesPath, "reader", nil, 403)
	apiCall[errorCode](t, srv, http.MethodGet, templatesPath, "bob", nil, 404)
	apiCall[errorCode](t, srv, http.MethodGet, firstStatePath, "hidden-admin", nil, 404)
	apiCall[errorCode](t, srv, http.MethodPatch, firstPath+"/settings", "hidden-admin", map[string]string{"baseBranch": "hidden"}, 404)
	apiCall[errorCode](t, srv, http.MethodPatch, firstPath+"/settings", "reader", map[string]string{"baseBranch": "denied"}, 403)
	visible := apiCall[[]struct {
		CanManageDeploymentTemplates bool `json:"canManageDeploymentTemplates"`
	}](t, srv, http.MethodGet, base+"/workspaces", "alice", nil, 200)
	if len(visible) != 1 || !visible[0].CanManageDeploymentTemplates {
		t.Fatalf("workspace management capability: %+v", visible)
	}
	if empty := apiCall[catalog](t, srv, http.MethodGet, templatesPath, "alice", nil, 200); empty.DefaultTemplateID != nil || empty.Templates == nil || len(empty.Templates) != 0 {
		t.Fatalf("empty catalog: %+v", empty)
	}
	invalid := sampleDraft("Invalid", "integration", "qa", "staging", "main")
	apiCall[errorCode](t, srv, http.MethodPost, templatesPath, "alice", invalid, 400)
	v1Draft := sampleDraft("Internal", "integration", "qa", "staging", "deploy/staging")
	conflictingDraft := v1Draft
	conflictingDraft.Targets = append(slices.Clone(v1Draft.Targets), lines.Target{
		ID: "canary", Name: "Canary", Environment: "canary", SuccessBranch: "deploy/staging",
	})
	assertSuccessBranchOverlap(t, apiCall[branchOverlapResponse](t, srv, http.MethodPost, templatesPath, "alice", conflictingDraft, 400),
		"canary", "deploy/staging", "qa", "deploy/staging")
	v1 := apiCall[Version](t, srv, http.MethodPost, templatesPath, "alice", v1Draft, 201)
	if v1.Version != 1 || v1.CreatedBy != "alice" || v1.Targets[0].SuccessBranch != "deploy/staging" {
		t.Fatalf("unexpected first version: %+v", v1)
	}
	conflictingDraft.Targets[1].SuccessBranch = "deploy/staging/canary"
	assertSuccessBranchOverlap(t, apiCall[branchOverlapResponse](t, srv, http.MethodPut, templatesPath+"/"+v1.TemplateID,
		"alice", updateRequest{v1.Version, conflictingDraft}, 400), "canary", "deploy/staging/canary", "qa", "deploy/staging")
	assertSuccessBranchOverlap(t, apiCall[branchOverlapResponse](t, srv, http.MethodPut, firstPath+"/lines", "alice", struct {
		ExpectedRevision domain.Revision `json:"expectedRevision"`
		lines.Topology
	}{initial.Revision, conflictingDraft.Topology}, 400), "canary", "deploy/staging/canary", "qa", "deploy/staging")
	listed := apiCall[catalog](t, srv, http.MethodGet, templatesPath, "alice", nil, 200)
	if listed.DefaultTemplateID == nil || *listed.DefaultTemplateID != v1.TemplateID || len(listed.Templates) != 1 {
		t.Fatalf("catalog after creation: %+v", listed)
	}
	assertBranches(t, ctx, db, first.ID, oldBase, oldPattern)
	firstApplied := apiCall[boardState](t, srv, http.MethodPost, firstStatePath, "alice", applyRequest{v1.TemplateID, 1, initial.Revision}, 200)
	if firstApplied.Source == nil || firstApplied.Source.TemplateID != v1.TemplateID || firstApplied.Source.AppliedBy != "alice" {
		t.Fatalf("missing applied source: %+v", firstApplied)
	}
	assertBranches(t, ctx, db, first.ID, v1.BaseBranch, v1.TicketBranchPattern)
	if binding, err := db.BindingByBoard(ctx, first.ID); err != nil || binding.Settings.ScanIntervalSeconds != scanInterval {
		t.Fatalf("template overwrote a repo-specific setting: %+v, %v", binding.Settings, err)
	}

	second := apiCall[store.Board](t, srv, http.MethodPost, workspacePath+"/boards", "test-admin", map[string]any{
		"name": "Default service", "gitlab": gitlabBinding("2"),
	}, 201)
	secondPath := base + "/boards/" + second.ID
	secondStatePath := secondPath + "/deployment-template"
	secondApplied := apiCall[boardState](t, srv, http.MethodGet, secondStatePath, "alice", nil, 200)
	if secondApplied.Source == nil || secondApplied.Source.TemplateID != v1.TemplateID || secondApplied.Source.Version != 1 {
		t.Fatalf("new repo did not adopt the default: %+v", secondApplied)
	}
	assertBranches(t, ctx, db, second.ID, v1.BaseBranch, v1.TicketBranchPattern)
	secondView := apiCall[lines.View](t, srv, http.MethodGet, secondPath+"/lines", "alice", nil, 200)
	if secondView.Targets[0].Environment != "staging" || secondView.Targets[0].SuccessBranch != "deploy/staging" {
		t.Fatalf("default topology: %+v", secondView)
	}
	apiCall[errorCode](t, srv, http.MethodPost, workspacePath+"/boards", "test-admin", map[string]any{
		"name": "Collision", "gitlab": gitlabBinding("3"), "settings": map[string]string{"baseBranch": "deploy/staging"},
	}, 400)
	customTopology := lines.Topology{
		Lines: []lines.Line{{ID: "delivery", Name: "客製部署", Stages: []lines.Stage{
			{ID: "sandbox", Name: "沙盒", Kind: "deploy", TargetID: "sandbox"},
			{ID: "canary", Name: "灰度驗證", Kind: "deploy", TargetID: "canary"},
		}}},
		Targets: []lines.Target{{ID: "sandbox", Name: "沙盒", Environment: "internal/sandbox"},
			{ID: "canary", Name: "灰度驗證", Environment: "staging/blue", SuccessBranch: "deploy/canary"}},
	}
	customInput := map[string]any{
		"name": "Custom environments", "gitlab": gitlabBinding("3"), "topology": customTopology,
		"settings": map[string]any{"baseBranch": "custom/main", "ticketBranchPatterns": []string{"ticket/*", "deploy/*"}},
	}
	apiCall[errorCode](t, srv, http.MethodPost, workspacePath+"/boards", "test-admin", customInput, 400)
	customInput["settings"] = map[string]any{"baseBranch": "custom/main", "ticketBranchPatterns": []string{"ticket/*", "hotfix/*"}}
	custom := apiCall[store.Board](t, srv, http.MethodPost, workspacePath+"/boards", "test-admin", customInput, 201)
	assertBranches(t, ctx, db, custom.ID, "custom/main", "ticket/*", "hotfix/*")
	customView := apiCall[lines.View](t, srv, http.MethodGet, base+"/boards/"+custom.ID+"/lines", "alice", nil, 200)
	if len(customView.Lines) != 1 || customView.Lines[0].ID != "delivery" || !slices.Equal(customView.Targets, customTopology.Targets) {
		t.Fatalf("custom topology was not persisted: %+v", customView.Topology)
	}
	if optedOut := apiCall[boardState](t, srv, http.MethodGet, base+"/boards/"+custom.ID+"/deployment-template", "alice", nil, 200); optedOut.Source != nil {
		t.Fatalf("explicit opt out recorded a template: %+v", optedOut)
	}

	templatePath := templatesPath + "/" + v1.TemplateID
	// The new base equals the old success branch. Replacing both in one transaction is valid.
	v2Draft := sampleDraft("Internal v2", "deploy/staging", "smoke", "stage-green", "deploy/green")
	v2Draft.TicketBranchPatterns = []string{"change/*", "hotfix/*"}
	v2 := apiCall[Version](t, srv, http.MethodPut, templatePath, "alice", updateRequest{1, v2Draft}, 200)
	if v2.Version != 2 {
		t.Fatalf("expected v2, got %+v", v2)
	}
	staleTemplate := apiCall[errorCode](t, srv, http.MethodPut, templatePath, "alice", updateRequest{1, v1Draft}, 409)
	if staleTemplate.Code != "version_conflict" || staleTemplate.CurrentVersion != 2 {
		t.Fatalf("template CAS returned %+v", staleTemplate)
	}
	history := apiCall[[]Version](t, srv, http.MethodGet, templatePath+"/versions", "alice", nil, 200)
	if len(history) != 2 || history[0].Version != 2 || history[1].Name != v1.Name || history[1].Targets[0].SuccessBranch != "deploy/staging" {
		t.Fatalf("immutable history: %+v", history)
	}
	assertBranches(t, ctx, db, first.ID, v1.BaseBranch, v1.TicketBranchPattern)
	assertBranches(t, ctx, db, second.ID, v1.BaseBranch, v1.TicketBranchPattern)
	var intents int
	if err := db.Pool().QueryRow(ctx, `SELECT (SELECT count(*) FROM rebuild_intents) +
		(SELECT count(*) FROM deployment_line_rebuild_intents)`).Scan(&intents); err != nil || intents != 0 {
		t.Fatalf("saving a template enqueued rebuilds: %d, %v", intents, err)
	}
	latest := apiCall[store.Board](t, srv, http.MethodPost, workspacePath+"/boards", "test-admin", map[string]any{
		"name": "Latest defaults", "gitlab": gitlabBinding("5"), "settings": map[string]string{"baseBranch": "custom/integration"},
	}, 201)
	assertBranches(t, ctx, db, latest.ID, "custom/integration", v2.TicketBranchPatterns...)
	latestState := apiCall[boardState](t, srv, http.MethodGet, base+"/boards/"+latest.ID+"/deployment-template", "alice", nil, 200)
	if latestState.Source == nil || latestState.Source.Version != 2 {
		t.Fatalf("new repo did not adopt the latest default: %+v", latestState)
	}
	firstView := apiCall[lines.View](t, srv, http.MethodGet, firstPath+"/lines", "alice", nil, 200)
	var oldRun string
	err = db.Pool().QueryRow(ctx, `INSERT INTO orchestration_runs
		(board_id, environment, target_environment, created_at, snapshot, base_ref, preview_ref,
		status, line_id, stage_id, target_id, config_revision, source_revision)
		VALUES ($1,'staging','staging',now(),'{}','refs/heads/integration','refs/heads/preview/template-test',
		'deploying','internal','qa','qa',$2,$3) RETURNING id`, first.ID, firstView.ConfigRevision, firstView.Revision).Scan(&oldRun)
	if err != nil {
		t.Fatal(err)
	}
	firstView.Targets[0].Environment = "staging-repo-one"
	firstView.Targets[0].SuccessBranch = "deploy/repo-one"
	changed := apiCall[lines.View](t, srv, http.MethodPut, firstPath+"/lines", "alice", struct {
		ExpectedRevision domain.Revision `json:"expectedRevision"`
		lines.Topology
	}{firstView.Revision, firstView.Topology}, 200)
	var pinned string
	if err := db.Pool().QueryRow(ctx, `SELECT success_ref FROM orchestration_runs WHERE id = $1`, oldRun).Scan(&pinned); err != nil || pinned != "refs/heads/deploy/staging" {
		t.Fatalf("old run destination changed: %q, %v", pinned, err)
	}
	canaryDraft := sampleDraft("Canary", "canary-base", "qa", "canary", "deploy/staging/canary")
	canaryDraft.Targets[0].ID = "canary"
	canaryDraft.Lines[0].Stages[0].TargetID = "canary"
	canary := apiCall[Version](t, srv, http.MethodPost, templatesPath, "alice", canaryDraft, 201)
	assertSuccessBranchOverlap(t, apiCall[branchOverlapResponse](t, srv, http.MethodPost, firstStatePath, "alice",
		applyRequest{canary.TemplateID, canary.Version, changed.Revision}, 400), "canary", "deploy/staging/canary", "qa", "deploy/staging")
	assertBranches(t, ctx, db, first.ID, v1.BaseBranch, v1.TicketBranchPattern)
	if _, err := db.Pool().Exec(ctx, `UPDATE orchestration_runs SET status = 'succeeded' WHERE id = $1`, oldRun); err != nil {
		t.Fatal(err)
	}
	otherView := apiCall[lines.View](t, srv, http.MethodGet, secondPath+"/lines", "alice", nil, 200)
	if otherView.Targets[0].Environment != "staging" || otherView.Targets[0].SuccessBranch != "deploy/staging" {
		t.Fatalf("editing the first repo changed the second repo: %+v", otherView.Targets)
	}
	firstBeforeBranchEdit := apiCall[boardState](t, srv, http.MethodGet, firstStatePath, "alice", nil, 200)
	apiCall[store.Settings](t, srv, http.MethodPatch, firstPath+"/settings", "alice", map[string]string{"baseBranch": "repo-one/main"}, 200)
	stale := apiCall[errorCode](t, srv, http.MethodPost, firstStatePath, "alice", applyRequest{v1.TemplateID, 2, firstBeforeBranchEdit.Revision}, 409)
	if stale.Code != "revision_conflict" || stale.CurrentRevision <= firstBeforeBranchEdit.Revision {
		t.Fatalf("branch override did not invalidate apply CAS: %+v", stale)
	}
	var card string
	if err := db.Pool().QueryRow(ctx, `INSERT INTO cards (board_id, list_id, branch_ref, sha, position)
		VALUES ($1, $2, 'refs/heads/work/TEST-1', 'abc', 0) RETURNING id`, first.ID, firstView.LocalListID).Scan(&card); err != nil {
		t.Fatal(err)
	}
	state := apiCall[boardState](t, srv, http.MethodGet, firstStatePath, "alice", nil, 200)
	assigned := apiCall[lines.View](t, srv, http.MethodPatch, firstPath+"/lines/assignments", "test-admin", map[string]any{
		"expectedRevision": state.Revision, "operation": "add", "cardId": card,
		"destinations": []lines.Destination{{LineID: "internal", StageID: "qa"}},
	}, 200)
	blocked := apiCall[errorCode](t, srv, http.MethodPost, firstStatePath, "alice", applyRequest{v1.TemplateID, 2, assigned.Revision}, 409)
	if blocked.Code != "stage_in_use" {
		t.Fatalf("apply with an active assignment: %+v", blocked)
	}
	assertBranches(t, ctx, db, first.ID, "repo-one/main", v1.TicketBranchPattern)
	state = apiCall[boardState](t, srv, http.MethodGet, firstStatePath, "alice", nil, 200)
	if state.Revision != assigned.Revision || state.Source == nil || state.Source.Version != 1 || state.Source.ConfigRevision != firstApplied.ConfigRevision {
		t.Fatalf("failed apply changed revision or provenance: %+v", state)
	}
	updated := apiCall[boardState](t, srv, http.MethodPost, secondStatePath, "alice", applyRequest{v1.TemplateID, 2, secondApplied.Revision}, 200)
	if updated.Source == nil || updated.Source.Version != 2 || updated.ConfigRevision <= secondApplied.ConfigRevision {
		t.Fatalf("explicit v2 apply: %+v", updated)
	}
	assertBranches(t, ctx, db, second.ID, v2.BaseBranch, v2.TicketBranchPatterns...)

	apiCall[errorCode](t, srv, http.MethodGet, otherPath+"/deployment-templates/"+v1.TemplateID+"/versions", "bob", nil, 404)
	apiCall[errorCode](t, srv, http.MethodPut, otherPath+"/deployment-templates/default", "bob", map[string]string{"templateId": v1.TemplateID}, 404)
	otherBoard := apiCall[store.Board](t, srv, http.MethodPost, otherPath+"/boards", "test-admin", map[string]any{
		"name": "Other repo", "gitlab": gitlabBinding("4"),
	}, 201)
	otherStatePath := base + "/boards/" + otherBoard.ID + "/deployment-template"
	apiCall[errorCode](t, srv, http.MethodPost, otherStatePath, "bob", applyRequest{v1.TemplateID, 1, 1}, 404)
	assertBranches(t, ctx, db, otherBoard.ID, "main", "ticket/*")
	apiCall[errorCode](t, srv, http.MethodPut, templatesPath+"/default", "alice", map[string]any{"templateId": nil}, 204)
	cleared := apiCall[catalog](t, srv, http.MethodGet, templatesPath, "alice", nil, 200)
	remainingVersions := make(map[string]int64, len(cleared.Templates))
	for _, template := range cleared.Templates {
		remainingVersions[template.TemplateID] = template.Version
	}
	if cleared.DefaultTemplateID != nil || !maps.Equal(remainingVersions, map[string]int64{v2.TemplateID: v2.Version, canary.TemplateID: canary.Version}) {
		t.Fatalf("clearing the default changed template versions: %+v", cleared)
	}
}

func sampleDraft(name, base, stage, environment, branch string) Draft {
	return Draft{Name: name, Configuration: Configuration{
		BaseBranch: base, TicketBranchPattern: "work/*", Topology: lines.Topology{
			Lines: []lines.Line{{ID: "internal", Name: "Internal", Stages: []lines.Stage{
				{ID: stage, Kind: "deploy", Name: stage, TargetID: "qa"},
			}}},
			Targets: []lines.Target{{ID: "qa", Name: "QA", Environment: environment, SuccessBranch: branch}},
		},
	}}
}

func assertBranches(t *testing.T, ctx context.Context, db *store.Store, boardID, base string, patterns ...string) {
	t.Helper()
	binding, err := db.BindingByBoard(ctx, boardID)
	if err != nil || binding.Settings.BaseBranch != base || !slices.Equal(binding.Settings.TicketBranchPatterns(), patterns) {
		t.Fatalf("%s settings %+v, err %v, want %s and %q", boardID, binding.Settings, err, base, patterns)
	}
}

type errorCode struct {
	Code            string          `json:"code"`
	CurrentVersion  int64           `json:"currentVersion"`
	CurrentRevision domain.Revision `json:"currentRevision"`
}

type branchOverlapResponse struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Details map[string]string `json:"details"`
}

func assertSuccessBranchOverlap(t *testing.T, got branchOverlapResponse, targetID, branch, otherTargetID, otherBranch string) {
	t.Helper()
	want := map[string]string{"targetId": targetID, "branch": branch, "otherTargetId": otherTargetID, "otherBranch": otherBranch}
	if got.Code != "success_branch_overlap" || !maps.Equal(got.Details, want) || !strings.Contains(got.Message, "衝突") {
		t.Fatalf("success branch overlap response = %+v, want details %+v", got, want)
	}
}

func apiCall[T any](t *testing.T, srv http.Handler, method, path, token string, body any, status int) T {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(data))
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	srv.ServeHTTP(response, request)
	if response.Code != status {
		t.Fatalf("%s %s got %d, want %d: %s", method, path, response.Code, status, response.Body)
	}
	var result T
	if status != http.StatusNoContent {
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

type testIdentity struct{}

func (testIdentity) Authenticate(request *http.Request) (domain.Subject, error) {
	token, ok := strings.CutPrefix(request.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		return domain.Subject{}, errors.New("missing token")
	}
	return domain.Subject{ID: token}, nil
}

func gitlabBinding(projectID string) store.GitLabBinding {
	return store.GitLabBinding{BaseURL: "https://example.test", ProjectID: projectID, CredentialRef: "env:GL_TOKEN"}
}

func testStore(t *testing.T) (context.Context, *store.Store) {
	t.Helper()
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	schema := fmt.Sprintf("templates_test_%d", time.Now().UnixNano())
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema+",public")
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
