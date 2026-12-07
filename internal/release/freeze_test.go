package release

import (
	"net/http"
	"testing"
	"time"

	"husky/internal/board"
	"husky/internal/governance"
	"husky/internal/server"
)

type frozenResponse struct {
	Code    string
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
