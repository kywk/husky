package board

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"husky/internal/store"
)

func TestPostgresTicketSummaryBatchesProgress(t *testing.T) {
	for _, branches := range []int{1, 20} {
		t.Run(fmt.Sprint(branches), func(t *testing.T) {
			ctx, db := testStore(t)
			fixture := seedTicketSummaryFixture(t, ctx, db, branches)
			checkTicketSummaryFixture(t, fixture, branches)
			visible := []store.Board{fixture.boards[0], fixture.boards[2]}
			for _, test := range []struct {
				key     string
				queries int
			}{
				{"PAY-123", 5}, // Active branches with assignments and run history.
				{"PAY-124", 5}, // Active branches with no run.
				{"PAY-132", 1}, // Archive-only match.
				{"PAY-999", 1}, // No match.
			} {
				for _, boards := range [][]store.Board{fixture.boards, visible} {
					err := pgx.BeginTxFunc(ctx, db.Pool(), snapshotRead, func(tx pgx.Tx) error {
						log := &ticketQueryLog{Tx: tx}
						if _, err := readTicket(ctx, log, boards, test.key); err != nil {
							return err
						}
						if got := len(log.queries); got != test.queries {
							return fmt.Errorf("%s with %d visible repositories: %d queries, want %d", test.key, len(boards), got, test.queries)
						}
						return nil
					})
					if err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestTicketSummaryBatchesEmptyMatches(t *testing.T) {
	boards := []store.Board{{ID: "first"}, {ID: "second"}, {ID: "third"}}
	tx := &emptyTicketTx{}
	entries, err := readTicket(t.Context(), tx, boards, "PAY-123")
	if err != nil || entries == nil || len(entries) != 0 {
		t.Fatalf("empty ticket summary: %+v (%v)", entries, err)
	}
	want := [][]any{{[]string{"first", "second", "third"}, "PAY-123"}}
	if !reflect.DeepEqual(tx.calls, want) {
		t.Fatalf("ticket summary query arguments: %v, want one lookup with %v", tx.calls, want)
	}
}

type emptyTicketTx struct {
	pgx.Tx
	calls [][]any
}

func (tx *emptyTicketTx) Query(_ context.Context, _ string, args ...any) (pgx.Rows, error) {
	tx.calls = append(tx.calls, args)
	return emptyTicketRows{}, nil
}

type emptyTicketRows struct{ pgx.Rows }

func (emptyTicketRows) Close()     {}
func (emptyTicketRows) Next() bool { return false }
func (emptyTicketRows) Err() error { return nil }
