package controlcenter

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"husky/internal/store"
)

// HD-AC12 的固定資料量：每個看板 100 張活動卡、400 筆部署紀錄。
const (
	scaleBoards      = 50
	scaleCards       = 100
	scaleDeployments = 400
)

// TestPostgresScaleMeasurements 經由實際 TCP 量測讀取 API，方法見 docs/tracking/handoff/HD09.md。
// 耗時依機器而定，因此只記錄數字，不以 p95 判定成敗。
func TestPostgresScaleMeasurements(t *testing.T) {
	if os.Getenv("HUSKY_HD09_BENCH") == "" {
		t.Skip("set HUSKY_HD09_BENCH=1 to run the scale measurements")
	}
	f, boards := seedScaleDatabase(t)
	api := httptest.NewServer(f.api(t, f.db.Pool()))
	t.Cleanup(api.Close)
	workspace := f.workspacePath("scale")
	for _, route := range []struct{ name, path string }{
		{"overview", workspace + "/overview"},
		{"ticket-index", workspace + "/tickets"},
		{"board", "/api/v1/boards/" + boards[0]},
	} {
		plain := measureScale(t, api.URL+route.path, nil, http.StatusOK)
		t.Logf("%s identity: %s", route.name, plain)
		compressed := measureScale(t, api.URL+route.path, http.Header{"Accept-Encoding": {"gzip"}}, http.StatusOK)
		t.Logf("%s gzip: %s encoding=%q", route.name, compressed, compressed.header.Get("Content-Encoding"))
		if tag := compressed.header.Get("ETag"); tag != "" {
			header := http.Header{"Accept-Encoding": {"gzip"}, "If-None-Match": {tag}}
			t.Logf("%s conditional: %s", route.name, measureScale(t, api.URL+route.path, header, http.StatusNotModified))
		}
	}
}

type scaleMeasurement struct {
	p50, p95 time.Duration
	bytes    int
	header   http.Header
}

func (m scaleMeasurement) String() string {
	return fmt.Sprintf("p50=%s p95=%s body_bytes=%d", m.p50.Round(100*time.Microsecond), m.p95.Round(100*time.Microsecond), m.bytes)
}

func measureScale(t *testing.T, url string, header http.Header, status int) scaleMeasurement {
	t.Helper()
	const warmups, samples = 5, 40
	// 關閉自動解壓縮，body_bytes 才是實際傳輸量。
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	defer client.CloseIdleConnections()
	var result scaleMeasurement
	var timings []time.Duration
	for i := range warmups + samples {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header = header.Clone()
		if request.Header == nil {
			request.Header = http.Header{}
		}
		request.Header.Set("X-Test-Actor", "full")
		started := time.Now()
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		elapsed := time.Since(started)
		response.Body.Close()
		if err != nil || response.StatusCode != status {
			t.Fatalf("HTTP %d, %v: %.200s", response.StatusCode, err, body)
		}
		result.bytes, result.header = len(body), response.Header
		if i >= warmups {
			timings = append(timings, elapsed)
		}
	}
	slices.Sort(timings)
	result.p50, result.p95 = timings[samples/2-1], timings[(samples*95+99)/100-1]
	return result
}

func seedScaleDatabase(t *testing.T) (postgresFixture, []string) {
	t.Helper()
	db := openMatrixDatabase(t)
	workspace, err := db.CreateWorkspace(t.Context(), "scale")
	if err != nil {
		t.Fatal(err)
	}
	f := postgresFixture{db: db, workspaces: map[string]string{"scale": workspace.ID}}
	f.policy = &fixturePolicy{primary: workspace.ID}
	var boards []string
	for n := range scaleBoards {
		b, err := db.CreateBoard(t.Context(), workspace.ID, fmt.Sprintf("service-%02d", n), store.GitLabBinding{
			BaseURL: "https://gitlab.example.test", ProjectID: fmt.Sprint(1000 + n), ProjectPath: fmt.Sprintf("scale/service-%02d", n),
			CredentialRef: "env:HUSKY_CC03_FIXTURE_CREDENTIAL",
		}, store.SettingsPatch{})
		if err != nil {
			t.Fatal(err)
		}
		boards = append(boards, b.ID)
		// 主單在服務間重複（1,700 張主單、每張約 3 個服務），部署紀錄平分到 DEV 與 SIT。
		ccExec(t, db, `
			INSERT INTO cards (board_id, list_id, branch_ref, ticket_key, sha, position)
			SELECT l.board_id, l.id, 'refs/heads/feature/SC-' || t.key || '-' || i, 'SC-' || t.key,
			       lpad(to_hex($2::int * 1000 + i), 40, '0'), i
			  FROM generate_series(1, $3::int) i
			  CROSS JOIN LATERAL (SELECT ($2::int * 37 + i) % 1700 AS key) t
			  JOIN board_lists l ON l.board_id = $1 AND l.kind = (ARRAY['local','dev','sit'])[1 + i % 3]
		`, b.ID, n, scaleCards)
		ccExec(t, db, scaleDeploymentsSQL, b.ID, scaleDeployments)
	}
	ccExec(t, db, `ANALYZE`)
	var cards, deployments, confirmed int
	if err := db.Pool().QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM cards WHERE archived_at IS NULL), (SELECT count(*) FROM orchestration_deployments),
		(SELECT count(*) FROM control_center_target_observations WHERE state = 'confirmed')`).
		Scan(&cards, &deployments, &confirmed); err != nil {
		t.Fatal(err)
	}
	if cards != scaleBoards*scaleCards || deployments != scaleBoards*scaleDeployments || confirmed != scaleBoards*2 {
		t.Fatalf("seeded cards=%d deployments=%d confirmed=%d", cards, deployments, confirmed)
	}
	t.Logf("boards=%d cards=%d deployments=%d", len(boards), cards, deployments)
	return f, boards
}

// 每筆部署帶 8 張卡的快照與合併步驟。依序寫入讓觸發器記下各環境最後一次成功版本。
var scaleDeploymentsSQL = strings.TrimSpace(`
	WITH lists AS (
	    SELECT id, upper(kind) AS environment FROM board_lists WHERE board_id = $1 AND kind IN ('dev','sit')
	), members AS (
	    SELECT list_id, jsonb_agg(jsonb_build_object('cardId', id, 'ticketKey', ticket_key,
	               'branchRef', branch_ref, 'sha', sha, 'branchPresent', true) ORDER BY position) AS cards
	      FROM (SELECT *, row_number() OVER (PARTITION BY list_id ORDER BY position) AS n
	              FROM cards WHERE board_id = $1) c
	     WHERE n <= 8 GROUP BY list_id
	), runs AS (
	    INSERT INTO orchestration_runs (board_id, list_id, environment, target_environment, created_at, snapshot,
	        base_ref, preview_ref, candidate_sha, status)
	    SELECT $1, l.id, l.environment, l.environment, now() - ($2::int - n) * interval '1 hour',
	           jsonb_build_object('listRevision', 1, 'baseSha', repeat('1', 40), 'cards', m.cards),
	           'refs/heads/main', 'refs/heads/preview/' || gen_random_uuid(),
	           replace(gen_random_uuid()::text, '-', '') || '00000000', 'succeeded'
	      FROM generate_series(1, $2::int) n
	      JOIN lists l ON l.environment = CASE WHEN n % 2 = 0 THEN 'DEV' ELSE 'SIT' END
	      JOIN members m ON m.list_id = l.id
	    RETURNING id, board_id, environment, created_at, candidate_sha, preview_ref, snapshot
	), steps AS (
	    INSERT INTO orchestration_merge_steps (run_id, ordinal, kind, card_id, input_sha, status)
	    SELECT r.id, c.ordinality - 1, 'card', (c.value->>'cardId')::uuid, c.value->>'sha', 'merged'
	      FROM runs r CROSS JOIN LATERAL jsonb_array_elements(r.snapshot->'cards') WITH ORDINALITY c
	), dispatches AS (
	    INSERT INTO orchestration_dispatches (operation_id, board_id, run_id, candidate_ref, candidate_sha,
	        environment, target_environment, artifact_id, explicit_target, dispatch_started_at, closed_at)
	    SELECT 'op-' || id, board_id, id, preview_ref, candidate_sha, environment, environment, '', false,
	           created_at, created_at
	      FROM runs
	    RETURNING operation_id, candidate_sha, environment, closed_at
	)
	INSERT INTO orchestration_deployments (operation_id, status, started_at, finished_at, pipeline_id, deployment_id, evidence)
	SELECT operation_id, 'succeeded', closed_at, closed_at, 'p-' || operation_id, 'd-' || operation_id,
	       jsonb_build_object('environment', environment, 'sha', candidate_sha, 'artifactId', 'artifact-' || operation_id,
	           'deploymentId', 'd-' || operation_id, 'deployedAt', closed_at,
	           'pipeline', jsonb_build_object('id', 'p-' || operation_id, 'url', 'https://gitlab.example.test/p'))
	  FROM dispatches ORDER BY closed_at
`)
