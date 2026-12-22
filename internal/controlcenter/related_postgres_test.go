package controlcenter

import (
	"regexp"
	"testing"
	"time"

	"husky/internal/branchref"
	"husky/internal/domain"
)

func TestPostgresRelatedServices(t *testing.T) {
	f := seedMatrixDatabase(t)
	api := f.api(t, f.db.Pool())
	web, staff, cms := f.boards["commerce-crm"], f.boards["commerce-staff"], f.boards["commerce-cms"]
	list := ccID(t, f.db, `INSERT INTO board_lists (board_id, kind, release_key, position)
		VALUES ($1, 'release', 'R-17', 90) RETURNING id::text`, web)
	key := regexp.MustCompile(`^(HD-[0-9]+)-`)
	addCard := func(boardID, listID, branch string) domain.CardSnapshot {
		card := domain.CardSnapshot{BranchRef: "refs/heads/" + branch, TicketKey: branchref.TicketKey(key, branchref.Heads+branch),
			SHA: fixtureSnapshot().BaseSHA, BranchPresent: true}
		card.CardID = ccID(t, f.db, `INSERT INTO cards (board_id, list_id, branch_ref, ticket_key, sha, position)
			SELECT $1, id, $3, $4, $5, 90 FROM board_lists
			 WHERE board_id = $1 AND (id::text = $2 OR ($2 = '' AND kind = 'local')) RETURNING id::text`,
			boardID, listID, card.BranchRef, card.TicketKey, card.SHA)
		return card
	}
	webCard := addCard(web, list, "HD-17-web")
	addCard(staff, "", "HD-17-staff")
	addCard(cms, "", "HD-17-cms")

	ccExec(t, f.db, `UPDATE workspaces SET ticket_url_template='https://issues.example/{ticketKey}' WHERE id=$1`, f.workspaces["commerce"])
	ccExec(t, f.db, `INSERT INTO workspace_ticket_metadata(workspace_id,ticket_key,title,notes,updated_by)
 VALUES($1,'HD-17','標題','備註','full')`, f.workspaces["commerce"])
	path := "/api/v1/releases/" + list + "/related-services"
	get := func(actor string) []RelatedService {
		return matrixGET[RelatedServices](t, api, path, actor, 200).Items
	}
	for _, item := range get("full") {
		if item.Title != "標題" || item.Notes != "備註" || item.ExternalURL != "https://issues.example/HD-17" {
			t.Fatal(item)
		}
	}
	states := func(items []RelatedService) map[string]string {
		result := make(map[string]string)
		for _, item := range items {
			result[item.BoardID] = item.State + " " + item.HighestEnvironment
		}
		return result
	}
	if got := states(get("full")); len(got) != 2 || got[staff] != "not_deployed " || got[cms] != "not_deployed " {
		t.Fatalf("local only: %v", got)
	}

	// A source list alone must not put a ticket in a batch. A line-only
	// assignment must work even when the source card is in local.
	ccExec(t, f.db, `DELETE FROM deployment_line_assignments WHERE board_id=$1 AND release_list_id=$2`, web, list)
	if got := get("full"); len(got) != 0 {
		t.Fatalf("unassigned source leaked into batch: %+v", got)
	}
	ccExec(t, f.db, `UPDATE cards SET list_id=(SELECT id FROM board_lists WHERE board_id=$1 AND kind='local')
		WHERE board_id=$1 AND id=$2`, web, webCard.CardID)
	ccExec(t, f.db, `INSERT INTO deployment_line_assignments(board_id,card_id,line_id,stage_id,release_list_id,position)
		SELECT board_id,$3,line_id,stage_id,list_id,0 FROM deployment_line_release_batches WHERE board_id=$1 AND list_id=$2`,
		web, list, webCard.CardID)
	if got := states(get("full")); len(got) != 2 || got[staff] == "" || got[cms] == "" {
		t.Fatalf("line-only batch: %v", got)
	}

	// 正式封存的舊分支，只有在沒有進行中分支時代表該服務進度。
	card := addCard(cms, "", "HD-17-cms-released")
	snapshot := fixtureSnapshot()
	snapshot.Cards = []domain.CardSnapshot{card}
	run := f.newRun(t, cms, "dev", "DEV", snapshot, card.SHA, domain.RunSucceeded, time.Now(), "")
	f.addAttempt(t, run, "related-dev", domain.DeploymentSucceeded,
		&domain.DeploymentEvidence{Environment: "DEV", DeployedAt: time.Now(), DeploymentID: "d-17", SHA: card.SHA, ArtifactID: "sha256:17",
			Pipeline: domain.Pipeline{ID: "17", URL: "https://gitlab.test/p/17"}}, time.Now())
	if got := states(get("full")); got[cms] != "deployed DEV" {
		t.Fatalf("highest confirmed: %v", got)
	}

	for _, definition := range f.Workspaces[0].Boards {
		if definition.ID == "commerce-cms" {
			f.policy.hide = definition.Repository.ProjectID
		}
	}
	if got := states(get("full")); len(got) != 1 || got[staff] == "" {
		t.Fatalf("invisible board leaked: %v", got)
	}
	matrixGET[struct{}](t, api, "/api/v1/releases/not-an-id/related-services", "full", 404)
}
