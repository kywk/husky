package plugins

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/puddle/v2"

	"husky/internal/plugintransport"
)

func TestMachineErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{conflict("stale_lease"), false},
		{fmt.Errorf("wrapped: %w", conflict("result_conflict")), false},
		{errors.New("unexpected"), false},
		{puddle.ErrClosedPool, true},
		{context.DeadlineExceeded, true},
		{&pgconn.PgError{Code: "57P01"}, true},
		{&pgconn.PgError{Code: "40001"}, true},
		{&pgconn.PgError{Code: "23505"}, false},
	} {
		if got := errors.Is(machineError(tc.err), plugintransport.ErrUnavailable); got != tc.want {
			t.Errorf("%v: unavailable=%v want %v", tc.err, got, tc.want)
		}
	}
	if machineError(nil) != nil {
		t.Fatal("nil error changed")
	}
}
