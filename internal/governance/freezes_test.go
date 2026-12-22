package governance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type freezeRow struct{ err error }

func (r freezeRow) QueryRow(context.Context, string, ...any) pgx.Row { return r }
func (r freezeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	at := time.Date(2026, 1, 1, 8, 0, 0, 0, time.FixedZone("local", 8*3600))
	for _, i := range []int{2, 3, 6} {
		*dest[i].(*time.Time) = at
	}
	*dest[7].(**time.Time) = &at
	return nil
}

func TestFreezeTimesAndMissingRows(t *testing.T) {
	f, err := ScanFreeze(freezeRow{})
	if err != nil || f.CancelledAt == nil {
		t.Fatalf("%+v %v", f, err)
	}
	for _, at := range []time.Time{f.StartsAt, f.EndsAt, f.CreatedAt, *f.CancelledAt} {
		if at != time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) {
			t.Fatal(at)
		}
	}
	for _, failure := range []error{pgx.ErrNoRows, context.Canceled} {
		got, err := ActiveFreeze(t.Context(), freezeRow{failure}, "board")
		if got != nil || failure == pgx.ErrNoRows && err != nil || failure != pgx.ErrNoRows && !errors.Is(err, failure) {
			t.Errorf("got %v %v for %v", got, err, failure)
		}
	}
}
