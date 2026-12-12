package board

import (
	"regexp"
	"strings"
	"testing"

	"husky/internal/branchref"
	"husky/internal/domain"
	"husky/internal/server"
)

func TestCardLifecycleRules(t *testing.T) {
	for _, limit := range []int{500, 4000} {
		if !validCardText(strings.Repeat("字", limit), limit) || validCardText(strings.Repeat("字", limit+1), limit) || validCardText("", limit) || validCardText("a\x00", limit) {
			t.Fatalf("text limit %d", limit)
		}
	}
	for pattern, want := range map[string]string{"^ticket/(TW-[0-9]+)": "TW-5", "TW-[0-9]+": "TW-5", "^refs": ""} {
		if got := branchref.TicketKey(regexp.MustCompile(pattern), "refs/heads/ticket/TW-5"); got != want {
			t.Fatalf("%s: %q", pattern, got)
		}
	}
}

func TestPostgresCardLifecycle(t *testing.T) {
	ctx, db := testStore(t)
	b := seedBoard(t, ctx, db, "", "101")
	card := seedCard(t, ctx, db, b.ID, b.Dev, "TW-5-api", 0)
	live := seedCard(t, ctx, db, b.ID, b.Local, "TW-6-api", 0)
	user := func(name string) domain.Subject {
		return domain.Subject{ID: seedString(t, db.Pool().QueryRow(ctx, `INSERT INTO users(display_name,email) VALUES($1,'') RETURNING id`, name)), NamedUser: true}
	}
	actors := cc06NamedIdentity{"alice": user("甲"), "bob": user("乙"), "admin": {ID: "admin", NamedUser: true}}
	ticketFixtureExec(t, ctx, db, `INSERT INTO workspace_memberships (workspace_id, subject_id, role) VALUES ($1, 'admin', 'admin')`, b.WorkspaceID)
	srv, err := server.New(db, server.Options{Identity: actors, Authorization: testAuthorization{workspaceID: b.WorkspaceID}})
	if err != nil {
		t.Fatal(err)
	}
	Register(srv, db)
	if err := RegisterCardCollaboration(srv, db, nil); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/boards/" + b.ID + "/cards/"
	archive := base + card + "/archive"
	input := archiveRequest{b.Revision, "分支已移除"}
	for _, reason := range []string{"　", strings.Repeat("字", 501)} {
		requireJSON[any](t, request(srv, "POST", archive, "alice", archiveRequest{b.Revision, reason}), 400)
	}
	conflict := func(in archiveRequest, code string) {
		t.Helper()
		if got := requireJSON[map[string]any](t, request(srv, "POST", archive, "alice", in), 409); got["code"] != code {
			t.Fatal(got)
		}
	}
	conflict(input, "branch_still_present")
	ticketFixtureExec(t, ctx, db, `UPDATE cards SET branch_present=false WHERE id=$1`, card)
	conflict(archiveRequest{b.Revision + 1, input.Reason}, "revision_conflict")
	result := requireJSON[struct {
		Revision domain.Revision
		Archived bool
	}](t, request(srv, "POST", archive, "alice", input), 200)
	if !result.Archived || result.Revision != b.Revision+1 {
		t.Fatal(result)
	}
	conflict(archiveRequest{result.Revision, input.Reason}, "branch_still_present")
	check := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if err := db.Pool().QueryRow(ctx, sql, args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	check(`SELECT archived_at IS NOT NULL AND archived_reason=$2 AND archived_by=$3
		AND NOT EXISTS(SELECT 1 FROM deployment_line_assignments WHERE card_id=$1)
		AND NOT EXISTS(SELECT 1 FROM rebuild_intents WHERE list_id=$4)
		AND NOT EXISTS(SELECT 1 FROM deployment_line_rebuild_intents WHERE board_id=$5)
		AND EXISTS(SELECT 1 FROM governance_events WHERE subject_id=$1::uuid::text AND action='card.orphan_archived')
		FROM cards WHERE id=$1`, card, input.Reason, actors["alice"].ID, b.Dev, b.ID)
	ticketFixtureExec(t, ctx, db, `UPDATE boards SET ticket_key_pattern='^ticket/TW-([0-9]+)' WHERE id=$1`, b.ID)
	for _, preview := range []bool{true, false} {
		got := requireJSON[struct{ Changes []ticketKeyChange }](t, request(srv, "POST", base+"reextract-ticket-keys", "admin", map[string]bool{"dryRun": preview}), 200)
		if len(got.Changes) != 1 || got.Changes[0].CardID != live || got.Changes[0].OldTicketKey != "TW-6" || got.Changes[0].NewTicketKey != "6" {
			t.Fatal(got)
		}
		check(`SELECT (SELECT ticket_key FROM cards WHERE id=$1)='TW-5'
				AND (SELECT ticket_key FROM cards WHERE id=$2)=CASE WHEN $3 THEN 'TW-6' ELSE '6' END
				AND (SELECT count(*) FROM governance_events WHERE board_id=$4 AND action='board.ticket_keys_reextracted' AND detail->>'changedCount'='1')=CASE WHEN $3 THEN 0 ELSE 1 END`, card, live, preview, b.ID)
	}
	comments := base + live + "/comments"
	posted := requireJSON[cardComment](t, request(srv, "POST", comments, "alice", cardCommentInput{"原文", "10000000-0000-4000-8000-000000007001"}), 201)
	path := comments + "/" + posted.ID
	edit := map[string]string{"body": " 修改 "}
	for _, method := range []string{"PATCH", "DELETE"} {
		requireJSON[any](t, request(srv, method, path, "bob", edit), 403)
	}
	requireJSON[any](t, request(srv, "PATCH", path, "alice", map[string]string{"body": " "}), 400)
	updated := requireJSON[cardComment](t, request(srv, "PATCH", path, "alice", edit), 200)
	if updated.UpdatedAt == nil || updated.Body != "修改" {
		t.Fatal(updated)
	}
	if res := request(srv, "DELETE", path, "alice", nil); res.Code != 204 || res.Body.Len() != 0 {
		t.Fatal(res)
	}
	requireJSON[any](t, request(srv, "PATCH", path, "alice", edit), 404)
	check(`SELECT deleted_by=author_id AND deleted_at IS NOT NULL FROM card_comments WHERE id=$1`, posted.ID)
	if page := requireJSON[cardCommentPage](t, request(srv, "GET", comments, "alice", nil), 200); len(page.Items) != 0 {
		t.Fatal(page)
	}
}
