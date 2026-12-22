package plugins

import (
	"context"
	"errors"
	"net"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/puddle/v2"

	"husky/internal/plugintransport"
)

// machineError marks errors the Runner may retry within its lease safety
// window: the database or this replica is temporarily unreachable. Business
// rejections (problem values) and anything unrecognised stay rejections, so an
// ambiguous failure never extends a lease.
func machineError(err error) error {
	if err == nil {
		return nil
	}
	var p problem
	if errors.As(err, &p) {
		return err
	}
	if transient(err) {
		return errors.Join(plugintransport.ErrUnavailable, err)
	}
	return err
}

func transient(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code[:2] {
		case "08", "53", "57": // connection, resources, operator intervention
			return true
		}
		return pgErr.Code == "40001" || pgErr.Code == "40P01"
	}
	var connect *pgconn.ConnectError
	var netErr net.Error
	return errors.As(err, &connect) || errors.As(err, &netErr) || pgconn.Timeout(err) || pgconn.SafeToRetry(err) ||
		errors.Is(err, puddle.ErrClosedPool) || errors.Is(err, context.DeadlineExceeded)
}
