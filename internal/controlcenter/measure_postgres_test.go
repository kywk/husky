package controlcenter

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"husky/internal/domain"
)

type matrixTrace struct{}
type matrixTraceKey struct{}

func (matrixTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, query pgx.TraceQueryStartData) context.Context {
	if queries, ok := ctx.Value(matrixTraceKey{}).(*[]pgx.TraceQueryStartData); ok {
		*queries = append(*queries, query)
	}
	return ctx
}

func (matrixTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestPostgresControlCenterMeasurements(t *testing.T) {
	dir := os.Getenv("HUSKY_CC03_BENCH_DIR")
	if dir == "" {
		t.Skip("set HUSKY_CC03_BENCH_DIR to save matrix measurements")
	}
	f := seedMatrixDatabase(t)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	config := f.db.Pool().Config()
	config.ConnConfig.Tracer = matrixTrace{}
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	api := f.api(t, pool)
	for _, size := range []string{"cc01", "expanded"} {
		if size == "expanded" {
			addPerformanceBranches(t, f)
		}
		ccExec(t, f.db, `ANALYZE boards, cards, deployment_line_configs, deployment_line_assignments,
		    orchestration_runs, orchestration_merge_steps, orchestration_dispatches, orchestration_deployments,
		    control_center_target_observations, release_archive_ticket_cards`)
		for _, actor := range []string{"full", "restricted"} {
			t.Run(size+"/"+actor, func(t *testing.T) {
				workspace := f.workspacePath("commerce")
				overview := matrixGET[Overview](t, api, workspace+"/overview", actor, 200)
				cell := workspace + "/overview/boards/" + f.boards["commerce-staff"] + "/cells/role:DEV/tickets"
				cellParams := url.Values{"snapshotId": {overview.SnapshotID}, "targetId": {"dev"}, "limit": {"5"}}
				firstCellPath := cell + "?" + cellParams.Encode()
				first := matrixGET[CellPage](t, api, firstCellPath, actor, 200)
				cellParams.Set("cursor", first.NextCursor)
				index := matrixGET[TicketPage](t, api, workspace+"/tickets?limit=2", actor, 200)
				indexParams := url.Values{"snapshotId": {index.SnapshotID}, "cursor": {index.NextCursor}, "limit": {"2"}}
				for _, route := range []struct {
					name, path string
					queryCount int
				}{
					{"overview", workspace + "/overview", 8},
					{"cell-first", firstCellPath, 5},
					{"cell-continuation", cell + "?" + cellParams.Encode(), 5},
					{"index-first", workspace + "/tickets?limit=2", 7},
					{"index-continuation", workspace + "/tickets?" + indexParams.Encode(), 5},
					{"single-ticket", workspace + "/tickets/COM-248", 0},
				} {
					t.Run(route.name, func(t *testing.T) {
						prefix := filepath.Join(dir, size+"-"+actor+"-"+route.name)
						queries := measureMatrix(t, api, actor, route.path, prefix, route.queryCount)
						if actor == "full" {
							saveMatrixPlans(t, pool, prefix, queries)
						}
					})
				}
			})
		}
	}
}

func measureMatrix(t *testing.T, api http.Handler, actor, path, prefix string, expectedQueries int) []pgx.TraceQueryStartData {
	t.Helper()
	const warmups, samples = 5, 30
	var timings []time.Duration
	var body []byte
	var queries []pgx.TraceQueryStartData
	for i := range warmups + samples {
		queries = nil
		ctx := context.WithValue(t.Context(), matrixTraceKey{}, &queries)
		started := time.Now()
		response := matrixResponse(ctx, api, path, actor)
		elapsed := time.Since(started)
		if response.Code != 200 {
			t.Fatalf("HTTP %d: %s", response.Code, response.Body)
		}
		if len(queries) != expectedQueries {
			t.Fatalf("SQL traced = %d, want %d", len(queries), expectedQueries)
		}
		body = response.Body.Bytes()
		if i >= warmups {
			timings = append(timings, elapsed)
		}
	}
	slices.Sort(timings)
	p95 := timings[(samples*95+99)/100-1]
	data := len(queries) - 2
	if len(queries) == 0 {
		// The legacy handler uses the main store pool. Its five batched reads use
		// the same two transaction and two authorization statements.
		data = 5
	}
	measurement := fmt.Sprintf("http=1 data_sql=%d total_sql=%d json_bytes=%d p95=%s samples=%d\n", data, data+4, len(body), p95, samples)
	t.Log(strings.TrimSpace(measurement))
	for _, artifact := range []struct {
		suffix string
		bytes  []byte
	}{{".json", body}, {".txt", []byte(measurement)}} {
		if err := os.WriteFile(prefix+artifact.suffix, artifact.bytes, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return queries
}

func saveMatrixPlans(t *testing.T, pool *pgxpool.Pool, prefix string, queries []pgx.TraceQueryStartData) {
	t.Helper()
	var plans strings.Builder
	for i, query := range queries {
		if !slices.Contains([]string{boardsSQL, targetsSQL, lineageSQL, branchesSQL, warningsSQL, snapshotPageSQL}, query.SQL) {
			continue
		}
		rows, err := pool.Query(t.Context(), "EXPLAIN (ANALYZE, BUFFERS) "+query.SQL, query.Args...)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&plans, "SQL %d\n%s\n\n", i+1, strings.Join(plan, "\n"))
	}
	if plans.Len() != 0 {
		if err := os.WriteFile(prefix+".plans.txt", []byte(plans.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func addPerformanceBranches(t *testing.T, f postgresFixture) {
	t.Helper()
	for _, alias := range []string{"commerce-cms", "commerce-staff", "commerce-crm"} {
		id := f.boards[alias]
		extra := domain.DeploymentTopology{Lines: []domain.DeploymentLine{{ID: "measure", Name: "measure"}}}
		for i := range 20 {
			target := fmt.Sprintf("bench-%02d", i)
			extra.Targets = append(extra.Targets, domain.DeploymentTarget{ID: target, Name: target, Environment: "bench/" + target})
			extra.Lines[0].Stages = append(extra.Lines[0].Stages,
				domain.DeploymentStage{ID: target, Name: target, TargetID: target, Kind: "deploy"})
		}
		f.addTopology(t, id, extra)
		ccExec(t, f.db, `
			WITH saved AS (
			    INSERT INTO cards (board_id,list_id,branch_ref,ticket_key,sha,position)
			    SELECT board_id,id,'refs/heads/test/COM-248-bench-' || n,'COM-248',$2,100+n
			      FROM board_lists CROSS JOIN generate_series(1,19) n
			     WHERE board_id=$1 AND kind='local' RETURNING id, board_id, position
			)
			INSERT INTO deployment_line_assignments (board_id,card_id,line_id,stage_id,position)
			SELECT board_id,id,'measure',target,position FROM saved
			CROSS JOIN (VALUES ('bench-00'),('bench-01')) stages(target)
		`, id, strings.Repeat("a", 40))
	}
}
