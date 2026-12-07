package release

import (
	"net/http"
	"strings"
	"testing"

	"husky/internal/board"
	"husky/internal/governance"
	"husky/internal/server"
)

type eventPage struct {
	Items      []governance.Entry `json:"items"`
	NextCursor string             `json:"nextCursor"`
}

func TestPostgresGovernanceEventsFollowReleaseCommands(t *testing.T) {
	db := releaseDatabase(t)
	g := newReleaseGit(t)
	fixture := seedRelease(t, db, g, "")
	state := NewStore(db, nil)
	api, err := server.New(db, server.Options{Identity: releaseIdentity{}, NamedUsersAreGlobalAdmins: true})
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(api, state)
	board.Register(api, db)
	var approver string
	if err := db.Pool().QueryRow(t.Context(), `INSERT INTO users (display_name,email) VALUES ('王小明','a@example.test') RETURNING id`).
		Scan(&approver); err != nil {
		t.Fatal(err)
	}

	// 重送相同核准與發版不重複記錄；續作另記一筆。
	approval := callReleaseForSubject[Approval](t, api, approver, http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
	callReleaseAs(t, api, approver, http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
	request := PublishRequest{Selection: fixture.selection, ApprovalID: approval.ID}
	started := callReleaseForSubject[Publish](t, api, "publisher", http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
	callReleaseAs(t, api, "publisher", http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
	if _, err := db.Pool().Exec(t.Context(), `UPDATE release_publish_jobs SET next_attempt_at=NULL, code='deploy_failed' WHERE id=$1`,
		started.ID); err != nil {
		t.Fatal(err)
	}
	callReleaseAs(t, api, "operator", http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)

	path := "/api/v1/boards/" + fixture.boardID + "/governance/events"
	first := callReleaseForSubject[eventPage](t, api, approver, http.MethodGet, path+"?limit=2", nil, http.StatusOK)
	rest := callReleaseForSubject[eventPage](t, api, approver, http.MethodGet, path+"?limit=2&cursor="+first.NextCursor, nil, http.StatusOK)
	if len(first.Items) != 2 || len(rest.Items) != 1 || rest.NextCursor != "" {
		t.Fatalf("pages = %+v / %+v", first, rest)
	}
	resumed, requested, approved := first.Items[0], first.Items[1], rest.Items[0]
	if resumed.Action != governance.ReleasePublishResumed || resumed.ActorID != "operator" || resumed.SubjectID != started.ID ||
		resumed.Detail["previousCode"] != "deploy_failed" {
		t.Fatalf("resume event = %+v", resumed)
	}
	if requested.Action != governance.ReleasePublishRequested || requested.ActorID != "publisher" || requested.Detail["releaseKey"] != "r1" {
		t.Fatalf("publish event = %+v", requested)
	}
	if approved.Action != governance.ReleaseApproved || approved.ActorName != "王小明" || approved.SubjectID != approval.ID || approved.At.IsZero() {
		t.Fatalf("approval event = %+v", approved)
	}
	callReleaseAs(t, api, approver, http.MethodGet, path+"?cursor=invalid", nil, http.StatusBadRequest)
	callReleaseAs(t, api, approver, http.MethodGet, path+"?limit=101", nil, http.StatusBadRequest)

	if _, err := db.Pool().Exec(t.Context(), `DELETE FROM governance_events`); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Fatalf("events must be append-only, got %v", err)
	}

	// 連線事件只回給看板管理者。
	if _, err := db.Pool().Exec(t.Context(), `INSERT INTO governance_events (workspace_id,actor_id,actor_name,action,subject_id,detail)
		VALUES ($1,'admin','','gitlab.connection_saved','c','{}')`, fixture.workspaceID); err != nil {
		t.Fatal(err)
	}
	admin := callReleaseForSubject[eventPage](t, api, approver, http.MethodGet, path, nil, http.StatusOK)
	if len(admin.Items) != 4 || !admin.Items[0].WorkspaceWide {
		t.Fatalf("admin events = %+v", admin.Items)
	}
	restricted := releaseAPI(t, db, state)
	reader := callReleaseForSubject[eventPage](t, restricted, "repo-reader", http.MethodGet, path, nil, http.StatusOK)
	if len(reader.Items) != 3 {
		t.Fatalf("reader events = %+v", reader.Items)
	}
	callReleaseAs(t, restricted, "other-workspace", http.MethodGet, path, nil, http.StatusNotFound)
}

func TestPostgresGovernanceEventsRecordManualBoardConnection(t *testing.T) {
	db := releaseDatabase(t)
	api := releaseAPI(t, db, NewStore(db, nil))
	workspace, err := db.CreateWorkspace(t.Context(), "Manual")
	if err != nil {
		t.Fatal(err)
	}
	created := callRelease[struct{ ID string }](t, api, http.MethodPost, "/api/v1/workspaces/"+workspace.ID+"/boards",
		map[string]any{"name": "Manual", "gitlab": map[string]string{
			"baseUrl": "http://127.0.0.1:9001", "projectId": "7", "credentialRef": "env:HUSKY_RELEASE_FIXTURE_TOKEN",
		}}, http.StatusCreated)
	events := callRelease[eventPage](t, api, http.MethodGet, "/api/v1/boards/"+created.ID+"/governance/events", nil, http.StatusOK)
	if len(events.Items) != 1 || events.Items[0].Action != governance.GitLabBoardConnected ||
		events.Items[0].ActorID != "development-admin" || events.Items[0].WorkspaceWide {
		t.Fatalf("manual connection events = %+v", events.Items)
	}
}
