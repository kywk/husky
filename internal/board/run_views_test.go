package board

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/release"
	"husky/internal/server"
	"husky/internal/store"
)

func TestRunReadRoutesRequireIdentity(t *testing.T) {
	api := runViewsAPI(t, &store.Store{}, "")
	for _, resource := range []string{
		"/boards/board/runs/summary",
		"/boards/board/runs/history?limit=0",
		"/boards/board/environments/UAT/run-failure",
		"/boards/board/deployment-lines/runs/run",
		"/releases/list/legacy-candidates",
	} {
		requireRunReadCode(t, api, "/api/v1"+resource, "", 401, "unauthenticated")
	}
}

func TestPostgresRunReadModels(t *testing.T) {
	ctx, db := testStore(t)
	board := seedBoard(t, ctx, db, "", "101")
	unreadable := seedBoard(t, ctx, db, board.WorkspaceID, "102")
	outside := seedBoard(t, ctx, db, "", "103")
	empty := seedBoard(t, ctx, db, board.WorkspaceID, "104")
	api := runViewsAPI(t, db, board.WorkspaceID)
	path := "/api/v1/boards/" + board.ID

	matching := seedCard(t, ctx, db, board.ID, board.Sit, "PAY-101-api", 0)
	changed := seedCard(t, ctx, db, board.ID, board.Sit, "PAY-102-api", 1)
	moved := seedCard(t, ctx, db, board.ID, board.Sit, "PAY-103-api", 2)
	olderRun := seedBlockedRun(t, ctx, db, board.ID, board.Sit, domain.EnvSIT, matching, changed, moved)
	execRunFixture(t, ctx, db, `UPDATE orchestration_runs SET created_at = '2026-01-01T00:00:00Z' WHERE id = $1`, olderRun)
	execRunFixture(t, ctx, db, `UPDATE cards SET sha = $2 WHERE id = $1`, changed, testCandidateSHA)
	execRunFixture(t, ctx, db, `UPDATE cards SET list_id = $2, position = 0 WHERE id = $1`, moved, board.Local)

	const latestDevID = "00000000-0000-0000-0000-000000000001"
	const configuredID = "00000000-0000-0000-0000-000000000002"
	execRunFixture(t, ctx, db, `
		INSERT INTO deployment_line_configs(board_id, revision, topology)
		SELECT board_id, 2, jsonb_build_object(
			'lines', (topology->'lines') || '[{"id":"internal","name":"Internal","stages":[{"id":"verify","name":"Verify","kind":"deploy","targetId":"slot-b"}]}]'::jsonb,
			'targets', (topology->'targets') || '[{"id":"slot-b","name":"Slot B","environment":"internal/b"}]'::jsonb)
		FROM deployment_line_configs WHERE board_id = $1 AND revision = 1
	`, board.ID)
	execRunFixture(t, ctx, db, `
		INSERT INTO orchestration_runs
			(id, board_id, list_id, environment, target_environment, created_at, snapshot, base_ref, preview_ref,
			 status, candidate_sha, line_id, stage_id, target_id, config_revision)
		VALUES
			($1, $3, $4, 'DEV', 'DEV', '2026-04-01T00:00:00Z', '{"cards":[]}', 'refs/heads/main', 'preview/dev/newest',
			 'blocked', '', NULL, NULL, NULL, NULL),
			($2, $3, NULL, 'internal/b', 'internal/b', '2026-04-01T00:00:00Z', '{"cards":[]}', 'refs/heads/main', 'preview/internal/newest',
			 'failed', $5, 'internal', 'verify', 'slot-b', 2)
	`, latestDevID, configuredID, board.ID, board.Dev, testCandidateSHA)
	seedRunAttempt(t, ctx, db, board.ID, configuredID, "configured-attempt", "internal/b", "ci_failed", false, nil)
	seedRunAttempt(t, ctx, db, board.ID, configuredID, "publication-attempt", "PROD", "deployment_failed", true, nil)

	insertDevRuns := func(count int, start time.Time) {
		execRunFixture(t, ctx, db, `
			INSERT INTO orchestration_runs
				(board_id, list_id, environment, target_environment, created_at, snapshot, base_ref, preview_ref, status)
			SELECT $1, $2, 'DEV', 'DEV', $3::timestamptz + n * interval '1 second',
			       '{"cards":[]}', 'refs/heads/main', 'preview/dev/' || gen_random_uuid(), 'blocked'
			FROM generate_series(1, $4::integer) n
		`, board.ID, board.Dev, start, count)
	}
	insertDevRuns(97, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))

	summaryPath := path + "/runs/summary"
	historyPath := path + "/runs/history"
	legacy := requireJSON[[]domain.Run](t, request(api, "GET", path+"/runs", "alice", nil), 200)
	if len(legacy) != 99 || legacy[0].ID != latestDevID || legacy[98].ID != olderRun || len(legacy[98].Steps) != 3 {
		t.Fatalf("legacy run list size or ordering changed: %d runs", len(legacy))
	}
	beforeSummary := request(api, "GET", summaryPath, "alice", nil)
	beforeHistory := request(api, "GET", historyPath, "alice", nil)
	tag := beforeSummary.Header().Get("ETag")
	conditional := httptest.NewRequest(http.MethodGet, summaryPath, nil)
	conditional.Header.Set("X-Test-Actor", "alice")
	conditional.Header.Set("If-None-Match", tag)
	unchanged := httptest.NewRecorder()
	api.ServeHTTP(unchanged, conditional)
	if tag == "" || unchanged.Code != http.StatusNotModified || unchanged.Body.Len() != 0 {
		t.Fatalf("unchanged summary with tag %q: status %d, %d body bytes", tag, unchanged.Code, unchanged.Body.Len())
	}
	summary := requireJSON[struct {
		BoardID string
		Lists   []orchestration.ListRunSummary
	}](t, beforeSummary, 200)
	if summary.BoardID != board.ID || len(summary.Lists) != 2 || summary.Lists[0].ID != latestDevID ||
		summary.Lists[1].ListID != board.Sit || summary.Lists[1].ID != olderRun || summary.Lists[1].Status != domain.RunBlocked {
		t.Fatalf("expected the latest run from each list: %+v", summary)
	}
	if want := (orchestration.CardStepSummary{CardID: matching, InputSHA: testSHA, Status: domain.StepMerged}); len(summary.Lists[1].Steps) != 1 || summary.Lists[1].Steps[0] != want {
		t.Fatalf("summary returned steps for changed or moved cards: %+v", summary.Lists[1].Steps)
	}
	history := requireJSON[orchestration.RunHistoryPage](t, beforeHistory, 200)
	if history.BoardID != board.ID || len(history.Items) != orchestration.RunHistoryPageSize || history.NextCursor == "" {
		t.Fatalf("unexpected history page: %+v", history)
	}
	if item := history.Items[0]; item.ID != configuredID || item.LineID != "internal" || item.StageID != "verify" ||
		item.TargetID != "slot-b" || item.TargetEnvironment != "internal/b" || item.DeploymentStatus != "ci_failed" ||
		item.Pipeline == nil || item.Pipeline.ID != "configured-attempt" || history.Items[1].ID != latestDevID {
		t.Fatalf("wrong history order, source, or deployment attempt: %+v", item)
	}
	for _, field := range []string{`"snapshot"`, `"steps"`, `"deployments"`, `"evidence"`} {
		if strings.Contains(beforeHistory.Body.String(), field) {
			t.Fatalf("history returned full detail field %s", field)
		}
	}

	insertDevRuns(9900, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	for _, check := range []struct {
		path string
		want []byte
	}{{summaryPath, beforeSummary.Body.Bytes()}, {historyPath, beforeHistory.Body.Bytes()}} {
		got := request(api, "GET", check.path, "alice", nil)
		if got.Code != 200 || !bytes.Equal(got.Body.Bytes(), check.want) {
			t.Fatalf("%s changed with history growth: status=%d, %d vs %d bytes", check.path, got.Code, got.Body.Len(), len(check.want))
		}
		t.Logf("%s: %d bytes at both 100 and 10,000 runs", check.path, len(check.want))
	}

	first := requireJSON[orchestration.RunHistoryPage](t, request(api, "GET", historyPath+"?limit=1", "alice", nil), 200)
	if len(first.Items) != 1 || first.Items[0].ID != configuredID || first.NextCursor == "" {
		t.Fatalf("unexpected first item: %+v", first)
	}
	// A newer insertion between requests must neither shift the cursor nor
	// cause the tied timestamp at the page boundary to lose a run.
	insertDevRuns(1, time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC))
	cursor := url.QueryEscape(first.NextCursor)
	second := requireJSON[orchestration.RunHistoryPage](t, request(api, "GET", historyPath+"?limit=1&cursor="+cursor, "alice", nil), 200)
	if len(second.Items) != 1 || second.Items[0].ID != latestDevID {
		t.Fatalf("missed tied run on next page: %+v", second)
	}

	slotHistory := requireJSON[orchestration.RunHistoryPage](t, request(api, "GET", historyPath+"?targetId=slot-b", "alice", nil), 200)
	if len(slotHistory.Items) != 1 || slotHistory.Items[0].ID != configuredID || slotHistory.NextCursor != "" {
		t.Fatalf("configured target history included unrelated runs: %+v", slotHistory)
	}
	devPath := historyPath + "?targetId=dev&limit=1"
	devFirst := requireJSON[orchestration.RunHistoryPage](t, request(api, "GET", devPath, "alice", nil), 200)
	if len(devFirst.Items) != 1 || devFirst.Items[0].TargetID != "dev" || devFirst.NextCursor == "" {
		t.Fatalf("expected paginated legacy target history: %+v", devFirst)
	}
	devCursor := url.QueryEscape(devFirst.NextCursor)
	devSecond := requireJSON[orchestration.RunHistoryPage](t, request(api, "GET", devPath+"&cursor="+devCursor, "alice", nil), 200)
	if len(devSecond.Items) != 1 || devSecond.Items[0].ID != latestDevID {
		t.Fatalf("target history lost its filter or cursor: %+v", devSecond)
	}
	requireRunReadCode(t, api, historyPath+"?targetId=slot-b&cursor="+devCursor, "alice", 400, "invalid_cursor")
	requireRunReadCode(t, api, devPath+"&cursor="+cursor, "alice", 400, "invalid_cursor")

	emptyHistory := "/api/v1/boards/" + empty.ID + "/runs/history"
	if noRuns := requireJSON[orchestration.RunHistoryPage](t, request(api, "GET", emptyHistory, "alice", nil), 200); noRuns.Items == nil || len(noRuns.Items) != 0 || noRuns.NextCursor != "" {
		t.Fatalf("unexpected empty history: %+v", noRuns)
	}
	requireRunReadCode(t, api, emptyHistory+"?cursor="+cursor, "alice", 400, "invalid_cursor")
	requireRunReadCode(t, api, historyPath+"?cursor=invalid", "alice", 400, "invalid_cursor")
	for _, limit := range []string{"0", "101", "abc", ""} {
		requireRunReadCode(t, api, historyPath+"?limit="+limit, "alice", 400, "invalid_limit")
	}

	const detailPath = "/deployment-lines/runs/"
	opened := requireJSON[domain.Run](t, request(api, "GET", path+detailPath+olderRun, "alice", nil), 200)
	if len(opened.Snapshot.Cards) != 3 || len(opened.Steps) != 3 || len(opened.Steps[1].ConflictFiles) != 1 {
		t.Fatalf("full detail lost original snapshot or steps: %+v", opened)
	}
	requireJSON[domain.Run](t, request(api, "GET", path+detailPath+configuredID, "alice", nil), 200)
	requireJSON[map[string]string](t, request(api, "GET", "/api/v1/boards/"+empty.ID+detailPath+olderRun, "alice", nil), 404)
	for _, boardID := range []string{unreadable.ID, outside.ID} {
		for _, resource := range []string{"/runs/summary", "/runs/history?limit=0", "/environments/UAT/run-failure"} {
			requireJSON[map[string]string](t, request(api, "GET", "/api/v1/boards/"+boardID+resource, "alice", nil), 404)
		}
	}
	requireJSON[map[string]string](t, request(api, "GET", summaryPath, "", nil), 401)
}

func TestPostgresLegacyRunFailureAndCandidates(t *testing.T) {
	ctx, db := testStore(t)
	board := seedBoard(t, ctx, db, "", "101")
	api := runViewsAPI(t, db, board.WorkspaceID)
	path := "/api/v1/boards/" + board.ID
	active := seedString(t, db.Pool().QueryRow(ctx, `INSERT INTO board_lists (board_id, kind, position, release_key, revision)
		VALUES ($1, 'release', 3, '20260101', 2) RETURNING id`, board.ID))
	archived := seedString(t, db.Pool().QueryRow(ctx, `INSERT INTO board_lists (board_id, kind, position, release_key, archived_at)
		VALUES ($1, 'release', 4, '20260102', now()) RETURNING id`, board.ID))
	candidate := seedBlockedRun(t, ctx, db, board.ID, active, domain.EnvUAT)
	stale := seedBlockedRun(t, ctx, db, board.ID, active, domain.EnvUAT)
	failed := seedBlockedRun(t, ctx, db, board.ID, archived, domain.EnvUAT)
	execRunFixture(t, ctx, db, `UPDATE orchestration_runs SET status = 'succeeded', candidate_sha = $3 WHERE id IN ($1, $2)`,
		candidate, stale, testCandidateSHA)
	execRunFixture(t, ctx, db, `UPDATE orchestration_runs SET snapshot = jsonb_set(snapshot, '{listRevision}', '2') WHERE id = $1`, candidate)
	for _, id := range []string{candidate, stale} {
		evidence := domain.DeploymentEvidence{
			Environment: domain.EnvUAT, SHA: testCandidateSHA, ArtifactID: "uat-artifact", DeploymentID: id,
			Pipeline:   domain.Pipeline{ID: "verified-pipeline", URL: "https://gitlab.example.test/pipeline/1"},
			DeployedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		seedRunAttempt(t, ctx, db, board.ID, id, id+"-uat", "UAT", "succeeded", false, &evidence)
	}
	seedRunAttempt(t, ctx, db, board.ID, failed, "archived-failure", "UAT", "deployment_failed", false, nil)
	seedRunAttempt(t, ctx, db, board.ID, candidate, "ignored-publication", "PROD", "ci_failed", true, nil)
	seedRunAttempt(t, ctx, db, board.ID, stale, "earlier-failure", "UAT", "ci_failed", false, nil)
	execRunFixture(t, ctx, db, `UPDATE orchestration_deployments SET finished_at = '2026-02-01T00:00:00Z'
		WHERE operation_id = 'archived-failure'`)
	fallback := requireJSON[struct {
		Failure *orchestration.EnvironmentFailure
	}](t, request(api, "GET", path+"/environments/UAT/run-failure", "alice", nil), 200)
	if failure := fallback.Failure; failure == nil || failure.RunID != failed || failure.Status != "deployment_failed" ||
		failure.Pipeline == nil || failure.Pipeline.ID != "archived-failure" || failure.At.Month() != time.February {
		t.Fatalf("unexpected fallback failure: %+v", fallback.Failure)
	}
	requireRunReadCode(t, api, path+"/environments/PROD/run-failure", "alice", 400, "invalid_environment")

	candidates := requireJSON[struct {
		BoardID       string
		ReleaseListID string
		ListRevision  domain.Revision
		Candidates    []release.Selection
	}](t, request(api, "GET", "/api/v1/releases/"+active+"/legacy-candidates", "alice", nil), 200)
	if candidates.BoardID != board.ID || candidates.ReleaseListID != active || candidates.ListRevision != 2 || len(candidates.Candidates) != 1 ||
		candidates.Candidates[0] != (release.Selection{RunID: candidate, ArtifactID: "uat-artifact"}) {
		t.Fatalf("legacy choices should use the current list revision: %+v", candidates)
	}
}

func runViewsAPI(t *testing.T, db *store.Store, workspaceID string) http.Handler {
	t.Helper()
	srv, err := server.New(db, server.Options{Identity: testIdentity{}, Authorization: testAuthorization{workspaceID: workspaceID}})
	if err != nil {
		t.Fatal(err)
	}
	Register(srv, db)
	orchestration.RegisterRoutes(srv, orchestration.NewStore(db.Pool()), nil)
	release.RegisterRoutes(srv, release.NewStore(db, nil))
	return srv
}

func requireRunReadCode(t *testing.T, api http.Handler, path, actor string, status int, code string) {
	t.Helper()
	got := requireJSON[map[string]string](t, request(api, "GET", path, actor, nil), status)
	if got["code"] != code {
		t.Fatalf("GET %s: got %v, want %s", path, got, code)
	}
}

func execRunFixture(t *testing.T, ctx context.Context, db *store.Store, query string, args ...any) {
	t.Helper()
	if _, err := db.Pool().Exec(ctx, query, args...); err != nil {
		t.Fatal(err)
	}
}

func seedRunAttempt(t *testing.T, ctx context.Context, db *store.Store, boardID, runID, operationID,
	environment, status string, publication bool, evidence *domain.DeploymentEvidence) {
	t.Helper()
	execRunFixture(t, ctx, db, `INSERT INTO orchestration_dispatches
		(operation_id, board_id, run_id, candidate_ref, candidate_sha, environment, target_environment, publication)
		VALUES ($1, $2, $3, 'refs/heads/preview/test', $4, $5, $5, $6)`,
		operationID, boardID, runID, testCandidateSHA, environment, publication)
	execRunFixture(t, ctx, db, `INSERT INTO orchestration_deployments (operation_id, status, started_at, pipeline_id, evidence)
		VALUES ($1, $2, '2026-01-01T00:00:00Z', $1, $3)`, operationID, status, evidence)
}
