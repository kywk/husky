package board

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/store"
)

func TestPostgresTicketSummaryBenchmark(t *testing.T) {
	dir := os.Getenv("HUSKY_TICKET_BENCH_DIR")
	if dir == "" {
		t.Skip("set HUSKY_TICKET_BENCH_DIR to save the ticket summary measurements")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, branches := range []int{1, 20} {
		t.Run(fmt.Sprint(branches), func(t *testing.T) {
			ctx, db := testStore(t)
			fixture := seedTicketSummaryFixture(t, ctx, db, branches)
			ticketFixtureExec(t, ctx, db, `ANALYZE boards, cards, deployment_line_assignments, orchestration_runs,
			    orchestration_merge_steps, orchestration_dispatches, orchestration_deployments, release_archive_ticket_cards`)
			for _, scope := range []struct {
				actor  string
				boards []store.Board
			}{
				{"all-repos", fixture.boards},
				{"alice", []store.Board{fixture.boards[0], fixture.boards[2]}},
			} {
				prefix := filepath.Join(dir, fmt.Sprintf("%02d-%s", branches, scope.actor))
				measureTicketSummary(t, fixture, scope.actor, prefix)
				logTicketQueries(t, t.Context(), db, scope.boards, prefix, branches == 20 && scope.actor == "all-repos")
			}
			checkTicketSummaryFixture(t, fixture, branches)
		})
	}
}

func measureTicketSummary(t *testing.T, fixture ticketSummaryFixture, actor, prefix string) {
	t.Helper()
	const warmups, samples = 5, 30
	var durations []time.Duration
	var body []byte
	for i := range warmups + samples {
		r := httptest.NewRequestWithContext(t.Context(), "GET", fixture.path+"PAY-123", nil)
		r.Header.Set("X-Test-Actor", actor)
		response := httptest.NewRecorder()
		started := time.Now()
		fixture.api.ServeHTTP(response, r)
		elapsed := time.Since(started)
		if response.Code != 200 {
			t.Fatalf("ticket summary returned %d: %s", response.Code, response.Body)
		}
		body = response.Body.Bytes()
		if i >= warmups {
			durations = append(durations, elapsed)
		}
	}
	slices.Sort(durations)
	p95 := durations[(samples*95+99)/100-1]
	t.Logf("%s: p95=%s (%d requests), response=%d bytes", actor, p95, samples, len(body))
	if err := os.WriteFile(prefix+".json", body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func logTicketQueries(t *testing.T, ctx context.Context, db *store.Store, boards []store.Board, prefix string, explain bool) {
	t.Helper()
	var plans strings.Builder
	err := pgx.BeginTxFunc(ctx, db.Pool(), snapshotRead, func(tx pgx.Tx) error {
		log := &ticketQueryLog{Tx: tx}
		if _, err := readTicket(ctx, log, boards, "PAY-123"); err != nil {
			return err
		}
		t.Logf("%d visible repositories: %d summary SQL statements", len(boards), len(log.queries))
		if !explain {
			return nil
		}
		seen := make(map[string]bool)
		for i, query := range log.queries {
			if seen[query.sql] {
				continue
			}
			seen[query.sql] = true
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+query.sql, query.args...)
			if err != nil {
				return err
			}
			plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			fmt.Fprintf(&plans, "SQL %d\n%s\n\n", i+1, strings.Join(plan, "\n"))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if explain {
		if err := os.WriteFile(prefix+".plans.txt", []byte(plans.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
