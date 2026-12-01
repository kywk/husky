package board

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/server"
	"husky/internal/store"
)

type ticketSummaryFixture struct {
	api       http.Handler
	path      string
	boards    []store.Board
	legacyIDs []string
	lineIDs   []string
}

type ticketSummaryPolicy struct{ testAuthorization }

func (ticketSummaryPolicy) CanReadRepository(_ context.Context, subject domain.Subject, _ string, repo domain.RepositoryID) (bool, error) {
	return subject.ID == "all-repos" || repo.ProjectID != "102", nil
}

func seedTicketSummaryFixture(t *testing.T, ctx context.Context, db *store.Store, branches int) ticketSummaryFixture {
	t.Helper()
	// Keep the API identifiers stable when comparing responses across revisions.
	ticketFixtureExec(t, ctx, db, `CREATE SEQUENCE ticket_summary_ids`)
	for _, table := range []string{"provider_instances", "boards", "board_lists", "cards",
		"deployment_line_assignments", "orchestration_runs", "release_publish_jobs"} {
		ticketFixtureExec(t, ctx, db, `ALTER TABLE `+table+` ALTER COLUMN id
		    SET DEFAULT lpad(nextval('ticket_summary_ids')::text, 32, '0')::uuid`)
	}

	at := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	fixture := ticketSummaryFixture{}
	var workspace string
	for i, project := range []string{"101", "102", "103"} {
		board := seedBoard(t, ctx, db, workspace, project)
		workspace = board.WorkspaceID
		fixture.boards = append(fixture.boards, board.Board)
		list, env := board.Dev, domain.EnvDEV
		switch i {
		case 1:
			list, env = board.Sit, domain.EnvSIT
		case 2:
			list = seedString(t, db.Pool().QueryRow(ctx, `INSERT INTO board_lists (board_id, kind, position, release_key)
			    VALUES ($1, 'release', 3, '20261205') RETURNING id`, board.ID))
			env = domain.EnvUAT
		}
		ticketFixtureExec(t, ctx, db, `INSERT INTO deployment_line_configs (board_id, revision, topology)
		    SELECT board_id, 2, jsonb_build_object(
		      'lines', (topology->'lines') || '[{"id":"canary","name":"內測","stages":[{"id":"verify","name":"驗證","kind":"deploy","targetId":"canary"}]}]'::jsonb,
		      'targets', (topology->'targets') || '[{"id":"canary","name":"內測槽","environment":"canary"}]'::jsonb)
		    FROM deployment_line_configs WHERE board_id=$1 AND revision=1`, board.ID)
		ticketFixtureExec(t, ctx, db, `UPDATE boards SET lines_config_revision=2 WHERE id=$1`, board.ID)

		snapshot := domain.RunSnapshot{ListRevision: 1, BaseSHA: testSHA}
		// Insert in reverse branch order so the response order has to come from the branch ref.
		for j := branches; j >= 1; j-- {
			branch := fmt.Sprintf("PAY-123-%02d", j)
			card := seedCard(t, ctx, db, board.ID, list, branch, branches-j)
			snapshot.Cards = append(snapshot.Cards, domain.CardSnapshot{CardID: card,
				BranchRef: "refs/heads/ticket/" + branch, TicketKey: "PAY-123", SHA: testSHA, BranchPresent: true})
		}
		ticketFixtureExec(t, ctx, db, `INSERT INTO deployment_line_assignments (board_id,card_id,line_id,stage_id,position)
		    SELECT board_id,id,'canary','verify',position FROM cards WHERE board_id=$1 AND ticket_key='PAY-123' ORDER BY position`, board.ID)
		newCard := seedCard(t, ctx, db, board.ID, board.Local, "PAY-124-new", 0)
		if i == 0 {
			ticketFixtureExec(t, ctx, db, `SELECT queue_deployment_line_rebuild($1,'canary','verify',NULL,$2)`, board.ID, at)
		}
		if i == 2 {
			ticketFixtureExec(t, ctx, db, `INSERT INTO deployment_line_assignments (board_id,card_id,line_id,stage_id,position)
			    VALUES ($1,$2,'canary','verify',$3)`, board.ID, newCard, branches)
		}

		// The legacy attempts tie on created_at, and the SIT conflict wins by run ID.
		legacy := seedSummaryLegacyRun(t, ctx, db, board.ID, list, env, snapshot, at, false)
		if env == domain.EnvSIT {
			legacy = seedSummaryLegacyRun(t, ctx, db, board.ID, list, env, snapshot, at, true)
		}
		fixture.legacyIDs = append(fixture.legacyIDs, legacy)
		line := seedString(t, db.Pool().QueryRow(ctx, `INSERT INTO orchestration_runs
		    (board_id, environment, target_environment, created_at, snapshot, base_ref, preview_ref,
		     candidate_sha, status, line_id, stage_id, target_id, config_revision, source_revision)
		    VALUES ($1,'canary','canary',$2,$3,'refs/heads/main','refs/heads/preview/canary/' || $1::uuid,
		        $4,'succeeded','canary','verify','canary',2,1) RETURNING id`, board.ID, at.Add(time.Second), snapshot, testCandidateSHA))
		fixture.lineIDs = append(fixture.lineIDs, line)
		seedSummaryDeployment(t, ctx, db, line, "canary", at.Add(time.Second))
		if env == domain.EnvUAT {
			seedSummaryDeployment(t, ctx, db, legacy, string(env), at)
			ticketFixtureExec(t, ctx, db, `INSERT INTO orchestration_environments
			    (board_id,environment,state,current_operation_id,last_success_operation_id,observed_target,observation_at)
			    VALUES ($1,'UAT','confirmed',$2,$2,'UAT',NULL)`, board.ID, legacy)
		}
		archive := seedArchive(t, ctx, db, board, "PAY-123-archived", "20261101", at.Add(-time.Hour))
		ticketFixtureExec(t, ctx, db, `UPDATE release_archives SET snapshot = jsonb_build_object(
		    'releaseKey', snapshot->'releaseKey', 'cards', snapshot->'cards') WHERE id=$1`, archive)
	}

	seedCard(t, ctx, db, fixture.boards[1].ID,
		seedString(t, db.Pool().QueryRow(ctx, `SELECT id FROM board_lists WHERE board_id=$1 AND kind='local'`, fixture.boards[1].ID)),
		"PAY-177-private", 1)
	srv, err := server.New(db, server.Options{Identity: testIdentity{}, Authorization: ticketSummaryPolicy{testAuthorization{workspaceID: workspace}}})
	if err != nil {
		t.Fatal(err)
	}
	Register(srv, db)
	fixture.api = srv
	fixture.path = "/api/v1/workspaces/" + workspace + "/tickets/"
	return fixture
}

func seedSummaryLegacyRun(t *testing.T, ctx context.Context, db *store.Store, board, list string, env domain.Environment, snapshot domain.RunSnapshot, at time.Time, blocked bool) string {
	t.Helper()
	status := domain.RunSucceeded
	target := string(env)
	if blocked {
		status, target = domain.RunBlocked, "" // An old SIT run without a pinned physical environment.
	}
	run := seedString(t, db.Pool().QueryRow(ctx, `INSERT INTO orchestration_runs
	    (board_id, list_id, environment, target_environment, created_at, snapshot, base_ref, preview_ref, candidate_sha, status)
	    VALUES ($1,$2,$3,$4,$5,$6,'refs/heads/main','refs/heads/preview/legacy/' || gen_random_uuid(),$7,$8) RETURNING id`,
		board, list, env, target, at, snapshot, testCandidateSHA, status))
	for i, card := range snapshot.Cards {
		step, conflicts := domain.StepMerged, []string{}
		if blocked {
			step = domain.StepPending
			if i == 0 {
				step, conflicts = domain.StepConflict, []string{"service.go"}
			}
		}
		ticketFixtureExec(t, ctx, db, `INSERT INTO orchestration_merge_steps
		    (run_id, ordinal, kind, card_id, input_sha, status, conflict_files) VALUES ($1,$2,'card',$3,$4,$5,$6)`,
			run, i, card.CardID, card.SHA, step, conflicts)
	}
	return run
}

func seedSummaryDeployment(t *testing.T, ctx context.Context, db *store.Store, run, environment string, at time.Time) {
	t.Helper()
	ticketFixtureExec(t, ctx, db, `INSERT INTO orchestration_dispatches
	    (operation_id,board_id,run_id,candidate_ref,candidate_sha,environment,target_environment,explicit_target)
	    SELECT id::text,board_id,id,preview_ref,candidate_sha,environment,$2,true FROM orchestration_runs WHERE id=$1`, run, environment)
	proof := domain.DeploymentEvidence{Environment: domain.Environment(environment), SHA: testCandidateSHA,
		ArtifactID: "artifact-" + run, DeploymentID: "deployment-" + run, DeployedAt: at,
		Pipeline: domain.Pipeline{ID: run, URL: "https://gitlab.example.test/pipelines/" + run}}
	ticketFixtureExec(t, ctx, db, `INSERT INTO orchestration_deployments
	    (operation_id,status,started_at,finished_at,pipeline_id,pipeline_url,deployment_id,evidence)
	    VALUES ($1,'succeeded',$2,$2,$1,$3,$4,$5)`, run, at, proof.Pipeline.URL, proof.DeploymentID, proof)
}

func ticketFixtureExec(t *testing.T, ctx context.Context, db *store.Store, sql string, args ...any) {
	t.Helper()
	if _, err := db.Pool().Exec(ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
}

func checkTicketSummaryFixture(t *testing.T, fixture ticketSummaryFixture, branches int) {
	t.Helper()
	all := requireJSON[[]ticketEntry](t, request(fixture.api, "GET", fixture.path+"PAY-123", "all-repos", nil), 200)
	partial := requireJSON[[]ticketEntry](t, request(fixture.api, "GET", fixture.path+"PAY-123", "alice", nil), 200)
	if len(all) != 3*(branches+1) || len(partial) != 2*(branches+1) {
		t.Fatalf("ticket rows full=%d partial=%d for %d branches per repo", len(all), len(partial), branches)
	}
	for i, board := range fixture.boards {
		entries := all[i*(branches+1) : (i+1)*(branches+1)]
		if i != 1 {
			visible := partial[(i/2)*(branches+1) : (i/2+1)*(branches+1)]
			if !reflect.DeepEqual(visible, entries) {
				t.Fatalf("partial visibility changed the visible entries: %+v", visible)
			}
		}
		for j, entry := range entries[:branches] {
			if entry.BoardID != board.ID || entry.BranchRef != fmt.Sprintf("refs/heads/ticket/PAY-123-%02d", j+1) ||
				entry.RunID != fixture.legacyIDs[i] || len(entry.Assignments) != 2 {
				t.Fatalf("active entry: %+v", entry)
			}
			primary, canary := entry.Assignments[0], entry.Assignments[1]
			if primary.LineID != "default" || primary.LatestRun == nil || primary.LatestRun.RunID != entry.RunID ||
				canary.LineID != "canary" || canary.Current == nil || canary.LastConfirmed == nil || canary.LatestRun == nil ||
				canary.Pending != (i == 0) || canary.Current.RunID != fixture.lineIDs[i] || canary.LastConfirmed.RunID != canary.Current.RunID ||
				canary.LatestRun.Pipeline == nil || canary.LatestRun.Pipeline.URL != canary.Current.Pipeline.URL {
				t.Fatalf("missing or misattributed assignment evidence: %+v", entry.Assignments)
			}
			if i == 1 && (entry.RunStatus != domain.RunBlocked || entry.FailedStep == nil || !slices.Equal(entry.FailedStep.ConflictFiles, []string{"service.go"})) {
				t.Fatalf("SIT conflict: %+v", entry)
			}
			if i == 2 && (entry.ReleaseKey != "20261205" || primary.ReleaseListID == "" || primary.Current == nil || primary.Current.RunID != entry.RunID) {
				t.Fatalf("UAT release scope or current proof: %+v / %+v", entry, primary)
			}
		}
		archive := entries[branches]
		if archive.BoardID != board.ID || archive.CardID != "" || archive.RunID != "" || archive.Assignments == nil ||
			len(archive.Assignments) != 0 || len(archive.Archives) != 1 || archive.Archives[0].ReleaseKey != "20261101" {
			t.Fatalf("old archive-only entry: %+v", archive)
		}
	}
	noRun := requireJSON[[]ticketEntry](t, request(fixture.api, "GET", fixture.path+"PAY-124", "alice", nil), 200)
	if len(noRun) != 2 || noRun[0].CardID == "" || noRun[0].RunID != "" || len(noRun[0].Assignments) != 0 ||
		noRun[1].CardID == "" || noRun[1].RunID != "" || len(noRun[1].Assignments) != 1 {
		t.Fatalf("new card without a run: %+v", noRun)
	}
	if a := noRun[1].Assignments[0]; a.TargetState != domain.EnvironmentConfirmed || a.Current != nil || a.LastConfirmed != nil || a.LatestRun != nil {
		t.Fatalf("new card inherited a deployment for a different card: %+v", a)
	}
	private := request(fixture.api, "GET", fixture.path+"PAY-177", "alice", nil)
	missing := request(fixture.api, "GET", fixture.path+"PAY-999", "alice", nil)
	if rows := requireJSON[[]ticketEntry](t, private, 200); rows == nil || len(rows) != 0 || private.Body.String() != missing.Body.String() {
		t.Fatalf("private and missing tickets differ: %s vs %s", private.Body, missing.Body)
	}
}

type ticketQuery struct {
	sql  string
	args []any
}

type ticketQueryLog struct {
	pgx.Tx
	queries []ticketQuery
}

func (tx *ticketQueryLog) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	tx.queries = append(tx.queries, ticketQuery{sql, args})
	return tx.Tx.Query(ctx, sql, args...)
}

func (tx *ticketQueryLog) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	tx.queries = append(tx.queries, ticketQuery{sql, args})
	return tx.Tx.QueryRow(ctx, sql, args...)
}
