package board

import (
	"context"
	"testing"
	"time"

	"husky/internal/domain"
	"husky/internal/store"
)

func TestTicketSingleListProjection(t *testing.T) {
	extra := ticketPlacement{ticketAssignment: ticketAssignment{
		LineID: "internal", StageID: "verify", ReleaseListID: "other", ReleaseKey: "R2",
	}}
	entry := ticketEntry{ListKind: domain.ListLocal}
	entry.addPlacement(extra)
	if entry.ListKind != domain.ListLocal || entry.ReleaseKey != "" {
		t.Fatalf("line-only batch changed local source: %+v", entry)
	}
	entry.addPlacement(ticketPlacement{legacyListID: "batch", ticketAssignment: ticketAssignment{
		LineID: "default", StageID: "uat", ReleaseListID: "batch", ReleaseKey: "R1",
	}})
	entry.addPlacement(ticketPlacement{ticketAssignment: ticketAssignment{LineID: "qa", StageID: "sit"}})
	if entry.ListKind != domain.ListRelease || entry.ReleaseKey != "R1" || len(entry.Assignments) != 3 {
		t.Fatalf("lost mirrored batch or supplemental assignments: %+v", entry)
	}
}

func TestPostgresTicketAssignmentProofs(t *testing.T) {
	ctx, db := testStore(t)
	visible := seedBoard(t, ctx, db, "", "101")
	private := seedBoard(t, ctx, db, visible.WorkspaceID, "102")
	other := seedBoard(t, ctx, db, visible.WorkspaceID, "103")
	cardID := seedCard(t, ctx, db, visible.ID, visible.Local, "PAY-123-api", 0)
	seedCard(t, ctx, db, private.ID, private.Local, "PAY-123-private", 0)
	seedCard(t, ctx, db, other.ID, other.Local, "PAY-123-worker", 0)
	if _, err := db.Pool().Exec(ctx, `
		INSERT INTO deployment_line_configs (board_id, revision, topology) VALUES ($1,2, '{
		 "lines": [
		   {"id":"formal","name":"正式","stages":[{"id":"a","name":"部署槽 A","kind":"deploy","targetId":"a"}]},
		   {"id":"internal","name":"內測","stages":[{"id":"b","name":"部署槽 B","kind":"deploy","targetId":"b"}]},
		   {"id":"smoke","name":"驗參","stages":[{"id":"verify","name":"準備","kind":"deploy","targetId":"a"}]}
		 ],"targets":[{"id":"a","name":"A","environment":"service-a"},{"id":"b","name":"B","environment":"service-b"}]
		}');
	`, visible.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `UPDATE boards SET lines_config_revision=2 WHERE id=$1`, visible.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `INSERT INTO deployment_line_assignments (board_id,card_id,line_id,stage_id,position)
		VALUES ($1,$2,'formal','a',0),($1,$2,'internal','b',0),($1,$2,'smoke','verify',0)`, visible.ID, cardID); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Microsecond)
	a := seedTicketAssignmentRun(t, ctx, db, visible.ID, cardID, "formal", "a", "a", "service-a", domain.RunSucceeded, at)
	b := seedTicketAssignmentRun(t, ctx, db, visible.ID, cardID, "internal", "b", "b", "service-b", domain.RunSucceeded, at.Add(time.Second))
	failed := seedTicketAssignmentRun(t, ctx, db, visible.ID, cardID, "internal", "b", "b", "service-b", domain.RunFailed, at.Add(2*time.Second))

	api := testAPI(t, db, testAuthorization{workspaceID: visible.WorkspaceID})
	path := "/api/v1/workspaces/" + visible.WorkspaceID + "/tickets/PAY-123"
	entries := requireJSON[[]ticketEntry](t, request(api, "GET", path, "alice", nil), 200)
	if len(entries) != 2 {
		t.Fatalf("expected two visible repos, got %+v", entries)
	}
	var assigned ticketEntry
	for _, entry := range entries {
		if entry.BoardID == visible.ID {
			assigned = entry
		} else if entry.BoardID != other.ID || len(entry.Assignments) != 0 {
			t.Fatalf("unrelated repo received deployment evidence: %+v", entry)
		}
	}
	if len(assigned.Assignments) != 3 {
		t.Fatalf("unexpected assigned branch: %+v", assigned)
	}
	slotA, slotB, shared := assigned.Assignments[0], assigned.Assignments[1], assigned.Assignments[2]
	if slotA.Current == nil || slotA.Current.RunID != a || slotA.Current.ArtifactID != "artifact-"+a ||
		slotA.Current.CardSHA != testSHA || slotA.Current.Routing == nil || slotA.Current.Routing.WeightBPS != 2500 {
		t.Fatalf("slot A lost confirmed proof: %+v", slotA)
	}
	if slotB.Current != nil || slotB.TargetState != domain.EnvironmentUnknown || slotB.LastConfirmed == nil || slotB.LastConfirmed.Routing != nil ||
		slotB.LastConfirmed.RunID != b || slotB.LatestRun == nil || slotB.LatestRun.RunID != failed || slotB.LatestRun.Reason != "不符的部署回條" ||
		slotB.LatestRun.Pipeline == nil || slotB.LatestRun.Pipeline.ID != failed {
		t.Fatalf("slot B lost its last proof or independent failure: %+v", slotB)
	}
	if shared.Current != nil || shared.LastConfirmed != nil || shared.LatestRun != nil {
		t.Fatalf("shared physical target attributed another assignment's proof: %+v", shared)
	}
}

func seedTicketAssignmentRun(t *testing.T, ctx context.Context, db *store.Store, boardID, cardID, line, stage, target, environment string, status domain.RunStatus, at time.Time) string {
	t.Helper()
	var runID string
	snapshot := domain.RunSnapshot{ListRevision: 1, BaseSHA: testSHA, Cards: []domain.CardSnapshot{{
		CardID: cardID, BranchRef: "refs/heads/ticket/PAY-123-api", TicketKey: "PAY-123", SHA: testSHA, BranchPresent: true,
	}}}
	err := db.Pool().QueryRow(ctx, `INSERT INTO orchestration_runs
		(board_id,environment,target_environment,created_at,snapshot,base_ref,preview_ref,candidate_sha,status,line_id,stage_id,target_id,config_revision,source_revision)
		VALUES ($1,$2,$2,$3,$4,'refs/heads/main','refs/heads/preview/line/' || gen_random_uuid(),$5,$6,$7,$8,$9,2,1) RETURNING id`,
		boardID, environment, at, snapshot, testCandidateSHA, status, line, stage, target).Scan(&runID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `INSERT INTO orchestration_dispatches
		(operation_id,board_id,run_id,candidate_ref,candidate_sha,environment,target_environment,explicit_target)
		SELECT id::text,board_id,id,preview_ref,candidate_sha,environment,target_environment,true
		FROM orchestration_runs WHERE id=$1`, runID); err != nil {
		t.Fatal(err)
	}
	pipeline := domain.Pipeline{ID: runID, URL: "https://gitlab.example/pipelines/" + runID}
	proof := &domain.DeploymentEvidence{Environment: domain.Environment(environment), SHA: testCandidateSHA, ArtifactID: "artifact-" + runID,
		DeploymentID: "deployment-" + runID, DeployedAt: at, Pipeline: pipeline}
	if target == "a" {
		proof.Routing = &domain.RoutingObservation{Controller: "router", ReceiptID: "receipt-a", WeightBPS: 2500, ObservedAt: at}
	}
	result, reason := domain.DeploymentSucceeded, ""
	if status == domain.RunFailed {
		result, reason, proof = domain.DeploymentFailed, "不符的部署回條", nil
	}
	if _, err := db.Pool().Exec(ctx, `INSERT INTO orchestration_deployments
		(operation_id,status,started_at,finished_at,pipeline_id,pipeline_url,deployment_id,evidence,reason)
		VALUES ($1,$2,$3,$3,$1,$4,$5,$6,$7)`, runID, result, at, pipeline.URL, "deployment-"+runID, proof, reason); err != nil {
		t.Fatal(err)
	}
	return runID
}
