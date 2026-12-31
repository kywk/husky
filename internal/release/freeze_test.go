package release

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"husky/internal/board"
	"husky/internal/governance"
	"husky/internal/server"
)

type frozenResponse struct {
	Code    string
	Message string
	Params  map[string]string
	Details struct {
		FreezeID string `json:"freezeId"`
		EndsAt   time.Time
		Reason   string
	}
}

func TestPostgresReleaseFreeze(t *testing.T) {
	db := releaseDatabase(t)
	fixture := seedRelease(t, db, newReleaseGit(t), "")
	api, err := server.New(db, server.Options{Identity: releaseIdentity{}, NamedUsersAreGlobalAdmins: true})
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(api, NewStore(db, nil))
	board.Register(api, db)
	var workspaceID string
	if err := db.Pool().QueryRow(t.Context(), `SELECT workspace_id FROM boards WHERE id=$1`, fixture.boardID).Scan(&workspaceID); err != nil {
		t.Fatal(err)
	}
	freezes := "/api/v1/workspaces/" + workspaceID + "/freezes"
	governancePath := "/api/v1/boards/" + fixture.boardID + "/governance"
	create := func(boardID string, from, to time.Duration) governance.Freeze {
		return callReleaseForSubject[governance.Freeze](t, api, "alice", http.MethodPost, freezes, map[string]any{
			"boardId": boardID, "startsAt": time.Now().Add(from), "endsAt": time.Now().Add(to), "reason": "年終結帳",
		}, http.StatusCreated)
	}
	cancel := func(id string, status int) {
		callReleaseAs(t, api, "alice", http.MethodPost, freezes+"/"+id+"/cancel", map[string]string{"reason": "提早解除"}, status)
	}
	callReleaseAs(t, api, "alice", http.MethodPost, freezes, map[string]any{
		"startsAt": time.Now().Add(-2 * time.Hour), "endsAt": time.Now().Add(-time.Hour), "reason": "已過期",
	}, http.StatusBadRequest)

	approval := callReleaseForSubject[Approval](t, api, "alice", http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
	request := PublishRequest{Selection: fixture.selection, ApprovalID: approval.ID}

	future := create(fixture.boardID, time.Hour, 2*time.Hour)
	wide := create("", -time.Hour, time.Hour)
	own := create(fixture.boardID, -time.Hour, 3*time.Hour)
	refused := callReleaseForSubject[frozenResponse](t, api, "bob", http.MethodPost, fixture.path("publish"), request, http.StatusConflict)
	if refused.Code != "release_frozen" || refused.Details.FreezeID != own.ID || !refused.Details.EndsAt.Equal(own.EndsAt) || refused.Details.Reason != "年終結帳" {
		t.Fatalf("refusal = %+v, want freeze %+v", refused, own)
	}
	endsAt := own.EndsAt.Format(time.RFC3339)
	if refused.Params["endsAt"] != endsAt || refused.Params["reason"] != "年終結帳" ||
		refused.Message != "目前在發版凍結期，無法建立新的發版工作。解除時間 "+endsAt+"；原因：年終結帳" {
		t.Fatalf("refusal text = %q, %v", refused.Message, refused.Params)
	}
	cancel(own.ID, http.StatusOK)
	cancel(own.ID, http.StatusConflict)
	state := callReleaseForSubject[struct{ ActiveFreeze *governance.Freeze }](t, api, "alice", http.MethodGet, governancePath, nil, http.StatusOK)
	if state.ActiveFreeze == nil || state.ActiveFreeze.ID != wide.ID {
		t.Fatalf("active freeze = %+v", state.ActiveFreeze)
	}
	callReleaseAs(t, api, "bob", http.MethodPost, fixture.path("publish"), request, http.StatusConflict)
	cancel(wide.ID, http.StatusOK)

	// 尚未開始的凍結期不阻擋。
	started := callReleaseForSubject[Publish](t, api, "bob", http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)

	// 凍結開始後，既有工作仍可查詢與續作。
	create("", -time.Minute, time.Hour)
	if _, err := db.Pool().Exec(t.Context(), `UPDATE release_publish_jobs SET next_attempt_at=NULL, phase='main_applied', main_sha=$2 WHERE id=$1`,
		started.ID, approval.SHA); err != nil {
		t.Fatal(err)
	}
	resumed := callReleaseForSubject[Publish](t, api, "bob", http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
	if resumed.ID != started.ID || resumed.Status == Retryable {
		t.Fatalf("resumed = %+v", resumed)
	}

	open := callReleaseForSubject[struct{ Items []governance.Freeze }](t, api, "alice", http.MethodGet, freezes, nil, http.StatusOK)
	all := callReleaseForSubject[struct{ Items []governance.Freeze }](t, api, "alice", http.MethodGet, freezes+"?includePast=true", nil, http.StatusOK)
	if len(open.Items) != 2 || len(all.Items) != 4 || open.Items[1].ID != future.ID {
		t.Fatalf("open = %+v, all = %+v", open.Items, all.Items)
	}

	events := callReleaseForSubject[eventPage](t, api, "alice", http.MethodGet, governancePath+"/events", nil, http.StatusOK)
	counts := map[governance.Action]int{}
	for _, event := range events.Items {
		counts[governance.Action(event.Action)]++
	}
	if counts[governance.FreezeCreated] != 4 || counts[governance.FreezeCancelled] != 2 {
		t.Fatalf("events = %+v", counts)
	}
}

func TestPostgresHotfixFreezeOverride(t *testing.T) {
	db := releaseDatabase(t)
	fixture := seedRelease(t, db, newReleaseGit(t), "")
	api, err := server.New(db, server.Options{Identity: releaseIdentity{}, NamedUsersAreGlobalAdmins: true})
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(api, NewStore(db, nil))
	board.Register(api, db)
	var revision int64
	if err := db.Pool().QueryRow(t.Context(), `SELECT revision FROM boards WHERE id=$1`, fixture.boardID).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	approval := callReleaseForSubject[Approval](t, api, "alice", http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
	callReleaseForSubject[governance.Freeze](t, api, "alice", http.MethodPost, "/api/v1/workspaces/"+fixture.workspaceID+"/freezes", map[string]any{
		"startsAt": time.Now().Add(-time.Hour), "endsAt": time.Now().Add(time.Hour), "reason": "年終結帳",
	}, http.StatusCreated)
	request := PublishRequest{Selection: fixture.selection, ApprovalID: approval.ID,
		FreezeOverride: &FreezeOverrideRequest{Reason: " 付款失敗 "}}
	publish := func(actor string, request PublishRequest, status int) string {
		return callReleaseAs(t, api, actor, http.MethodPost, fixture.path("publish"), request, status).Body.String()
	}

	// 一般批次不得覆寫。
	if body := publish("bob", request, http.StatusConflict); !strings.Contains(body, "release_frozen") {
		t.Fatal(body)
	}
	priority := func(expected int64, value string, status int) {
		callReleaseAs(t, api, "alice", http.MethodPut, fixture.path("priority"),
			map[string]any{"expectedRevision": expected, "priority": value}, status)
	}
	priority(revision, "urgent", http.StatusBadRequest)
	priority(revision+1, "hotfix", http.StatusConflict)
	priority(revision, "hotfix", http.StatusOK)
	priority(revision+1, "hotfix", http.StatusOK)

	plain := request
	plain.FreezeOverride = nil
	if body := publish("bob", plain, http.StatusConflict); !strings.Contains(body, "release_frozen") {
		t.Fatal(body)
	}
	blank := request
	blank.FreezeOverride = &FreezeOverrideRequest{Reason: " "}
	publish("bob", blank, http.StatusBadRequest)
	// 看板未開雙人規則，覆寫時仍強制。
	if body := publish("alice", request, http.StatusConflict); !strings.Contains(body, `"code":"second_approver_required"`) ||
		!strings.Contains(body, `"reason":"freeze_second_approver_required"`) || !strings.Contains(body, "凍結期覆寫要求核准者與發版者不同。") {
		t.Fatal(body)
	}
	started := callReleaseForSubject[Publish](t, api, "bob", http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
	if p := started.Policy; p == nil || !p.SecondApproverRequired || p.FreezeOverride == nil || p.FreezeOverride.Reason != "付款失敗" {
		t.Fatalf("policy = %+v", started.Policy)
	}
	priority(revision+1, "normal", http.StatusConflict)

	if _, err := db.Pool().Exec(t.Context(), `UPDATE release_publish_jobs SET next_attempt_at=NULL WHERE id=$1`, started.ID); err != nil {
		t.Fatal(err)
	}
	if body := publish("alice", plain, http.StatusConflict); !strings.Contains(body, "second_approver_required") {
		t.Fatal(body)
	}

	events := callReleaseForSubject[eventPage](t, api, "alice", http.MethodGet, "/api/v1/boards/"+fixture.boardID+"/governance/events", nil, http.StatusOK)
	counts := map[governance.Action]int{}
	for _, event := range events.Items {
		counts[governance.Action(event.Action)]++
		if governance.Action(event.Action) == governance.ReleasePublishRequested && event.Detail["reason"] != "付款失敗" {
			t.Fatalf("publish event = %+v", event)
		}
	}
	if counts[governance.ReleasePriorityUpdated] != 1 || counts[governance.ReleasePublishRequested] != 1 {
		t.Fatalf("events = %+v", counts)
	}
}
