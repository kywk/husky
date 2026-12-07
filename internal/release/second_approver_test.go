package release

import (
	"net/http"
	"testing"

	"husky/internal/board"
	"husky/internal/server"
)

type policyView struct {
	Revision              int
	RequireSecondApprover bool
	SecondApproverForced  bool
}

func TestPostgresSecondApproverRule(t *testing.T) {
	for _, forced := range []bool{false, true} {
		name := "board"
		if forced {
			name = "forced"
		}
		t.Run(name, func(t *testing.T) {
			db := releaseDatabase(t)
			fixture := seedRelease(t, db, newReleaseGit(t), "")
			api, err := server.New(db, server.Options{Identity: releaseIdentity{}, NamedUsersAreGlobalAdmins: true,
				RequireSecondApprover: forced})
			if err != nil {
				t.Fatal(err)
			}
			RegisterRoutes(api, NewStore(db, nil))
			board.Register(api, db)
			path := "/api/v1/boards/" + fixture.boardID + "/governance"
			on := map[string]any{"expectedRevision": 1, "requireSecondApprover": true}
			off := map[string]any{"expectedRevision": 2, "requireSecondApprover": false}

			updated := callReleaseForSubject[policyView](t, api, "alice", http.MethodPut, path, on, http.StatusOK)
			if updated.Revision != 2 || !updated.RequireSecondApprover || updated.SecondApproverForced != forced {
				t.Fatalf("policy = %+v", updated)
			}
			callReleaseAs(t, api, "alice", http.MethodPut, path, on, http.StatusConflict) // 過期修訂版
			if forced {
				callReleaseAs(t, api, "alice", http.MethodPut, path, off, http.StatusConflict)
				// 看板欄位即使是關閉狀態，部署層強制仍生效。
				if _, err := db.Pool().Exec(t.Context(), `UPDATE boards SET require_second_approver=false`); err != nil {
					t.Fatal(err)
				}
			}

			approval := callReleaseForSubject[Approval](t, api, "alice", http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
			own := PublishRequest{Selection: fixture.selection, ApprovalID: approval.ID}
			refused := callReleaseForSubject[struct{ Code string }](t, api, "alice", http.MethodPost, fixture.path("publish"), own, http.StatusConflict)
			if refused.Code != "second_approver_required" {
				t.Fatalf("refusal = %+v", refused)
			}
			started := callReleaseForSubject[Publish](t, api, "bob", http.MethodPost, fixture.path("publish"), own, http.StatusAccepted)
			if started.Policy == nil || !started.Policy.SecondApproverRequired {
				t.Fatalf("publish policy = %+v", started.Policy)
			}

			// 續作也檢查；事後關閉看板開關不放行原核准者。
			if _, err := db.Pool().Exec(t.Context(), `UPDATE release_publish_jobs SET next_attempt_at=NULL WHERE id=$1`, started.ID); err != nil {
				t.Fatal(err)
			}
			if !forced {
				callReleaseForSubject[policyView](t, api, "alice", http.MethodPut, path, off, http.StatusOK)
			}
			callReleaseAs(t, api, "alice", http.MethodPost, fixture.path("publish"), own, http.StatusConflict)
			callReleaseAs(t, api, "bob", http.MethodPost, fixture.path("publish"), own, http.StatusAccepted)

			events := callReleaseForSubject[eventPage](t, api, "alice", http.MethodGet, path+"/events", nil, http.StatusOK)
			policyChanges := 0
			for _, event := range events.Items {
				if event.Action == "policy.updated" {
					policyChanges++
				}
			}
			if want := map[bool]int{false: 2, true: 1}[forced]; policyChanges != want {
				t.Fatalf("policy events = %d, want %d: %+v", policyChanges, want, events.Items)
			}
		})
	}
}

// 未指定核准時，雙人規則下改用發版者以外的核准，即使自己的核准較新。
func TestPostgresSecondApproverPicksAnotherApproval(t *testing.T) {
	db := releaseDatabase(t)
	fixture := seedRelease(t, db, newReleaseGit(t), "")
	api, err := server.New(db, server.Options{Identity: releaseIdentity{}, NamedUsersAreGlobalAdmins: true, RequireSecondApprover: true})
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(api, NewStore(db, nil))
	first := callReleaseForSubject[Approval](t, api, "alice", http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
	callReleaseAs(t, api, "bob", http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
	started := callReleaseForSubject[Publish](t, api, "bob", http.MethodPost, fixture.path("publish"),
		PublishRequest{Selection: fixture.selection}, http.StatusAccepted)
	if started.ApprovalID != first.ID {
		t.Fatalf("approval = %s, want %s", started.ApprovalID, first.ID)
	}
}
