package controlcenter

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"husky/internal/board"
	"husky/internal/domain"
	"husky/internal/server"
	"husky/internal/store"
)

func TestPostgresWorkspaceTicketMetadata(t *testing.T) {
	f := seedMatrixDatabase(t)
	api := f.api(t, f.db.Pool())
	if err := board.RegisterCardCollaboration(api.(*server.Server), f.db, nil); err != nil {
		t.Fatal(err)
	}
	root := f.workspacePath("commerce")
	settings, meta := root+"/settings", root+"/tickets/COM-248/metadata"
	put := func(path, body string, status int) map[string]any {
		t.Helper()
		r := httptest.NewRequest("PUT", path, strings.NewReader(body))
		r.Header.Set("X-Test-Actor", "full")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("PUT %s: %d %s", path, w.Code, w.Body)
		}
		var data map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	const template = `{"ticketUrlTemplate":"https://issues.example/{ticketKey}"}`
	put(settings, template, 403)
	ccExec(t, f.db, `INSERT INTO workspace_memberships(workspace_id,subject_id,role) VALUES ($1,'full','admin')`, f.workspaces["commerce"])
	if got := put(settings, `{"ticketUrlTemplate":"javascript:{ticketKey}"}`, 400); got["code"] != "invalid_ticket_url_template" {
		t.Fatal(got)
	}
	put(settings, template, 200)
	if got := matrixGET[map[string]string](t, api, settings, "full", 200); got["ticketUrlTemplate"] != "https://issues.example/{ticketKey}" {
		t.Fatal(got)
	}
	if count := ccID(t, f.db, `SELECT count(*)::text FROM governance_events WHERE workspace_id=$1 AND actor_id='full' AND action='workspace.settings_updated'`, f.workspaces["commerce"]); count != "1" {
		t.Fatal(count)
	}
	want := domain.TicketFields{Title: "標題", Notes: "備註", ExternalURL: "https://issues.example/COM-248"}
	if got := matrixGET[store.TicketMetadata](t, api, meta, "full", 200); got.ExternalURL != want.ExternalURL || got.Title != "" {
		t.Fatal(got)
	}
	matrixGET[struct{}](t, api, meta, "empty", 404)
	put(meta, `{"title":"`+strings.Repeat("標", 201)+`","notes":""}`, 400)
	put(meta, `{"title":"","notes":"`+strings.Repeat("註", 4001)+`"}`, 400)
	put(meta, `{"title":"`+strings.Repeat("標", 200)+`","notes":"`+strings.Repeat("註", 4000)+`"}`, 200)
	old := matrixGET[Overview](t, api, root+"/overview", "full", 200)
	put(meta, `{"title":"標題","notes":"備註"}`, 200)
	if got := matrixGET[store.TicketMetadata](t, api, meta, "full", 200); got.TicketFields != want || got.UpdatedBy != "full" || got.UpdatedAt == nil {
		t.Fatal(got)
	}
	if got := matrixGET[store.TicketMetadata](t, api, f.workspacePath("identity")+"/tickets/COM-248/metadata", "full", 200); got.TicketFields != (domain.TicketFields{}) {
		t.Fatal(got)
	}
	staff := f.boards["commerce-staff"]
	cell := root + "/overview/boards/" + staff + "/cells/role:DEV/tickets?snapshotId="
	assertMatrixError(t, api, cell+old.SnapshotID, "full", 410, "snapshot_expired")
	overview := matrixGET[Overview](t, api, root+"/overview", "full", 200)
	if got := requireCell(t, overview, staff, "role:DEV").Preview[0].TicketFields; got != want {
		t.Fatal(got)
	}
	if got := matrixGET[CellPage](t, api, cell+overview.SnapshotID, "full", 200).Items[0].TicketFields; got != want {
		t.Fatal(got)
	}
	page := matrixGET[TicketPage](t, api, root+"/tickets", "full", 200)
	if !slices.ContainsFunc(page.Items, func(row TicketRow) bool { return row.TicketKey == "COM-248" && row.TicketFields == want }) {
		t.Fatal("missing COM-248 metadata in ticket index")
	}
	entries := matrixGET[[]domain.TicketFields](t, api, root+"/tickets/COM-248", "full", 200)
	if len(entries) < 3 {
		t.Fatal(entries)
	}
	for _, got := range entries {
		if got != want {
			t.Fatal(got)
		}
	}
	path := "/api/v1/boards/" + staff
	id := f.cards["staff-248-api"].CardID
	if got := matrixGET[domain.TicketFields](t, api, path+"/cards/"+id, "full", 200); got != want {
		t.Fatal(got)
	}
	found := false
	for _, list := range matrixGET[domain.Board](t, api, path, "full", 200).Lists {
		for _, card := range list.Cards {
			if card.ID == id {
				found = card.TicketTitle == want.Title && card.Notes == want.Notes && card.ExternalURL == want.ExternalURL
			}
		}
	}
	if !found {
		t.Fatal("missing board ticket metadata")
	}
	put(settings, `{"ticketUrlTemplate":""}`, 200)
	if got := matrixGET[store.TicketMetadata](t, api, meta, "full", 200); got.ExternalURL != "" || got.Title != want.Title {
		t.Fatal(got)
	}
}
