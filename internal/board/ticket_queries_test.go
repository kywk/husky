package board

import (
	"context"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"husky/internal/store"
)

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
