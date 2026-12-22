package store

import (
	"bytes"
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// LoginLimit is the rolling one-minute budget for each key.
type LoginLimit struct {
	Key   [32]byte
	Limit int
}

// AllowLogin atomically checks and records one attempt against every limit,
// using the database clock so replicas agree. Keys are locked in a fixed order
// to avoid deadlocks between concurrent attempts that share one of them.
func (s *Store) AllowLogin(ctx context.Context, limits []LoginLimit) (bool, error) {
	sorted := slices.Clone(limits)
	slices.SortFunc(sorted, func(a, b LoginLimit) int { return bytes.Compare(a.Key[:], b.Key[:]) })
	allowed := true
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, l := range sorted {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('login/' || encode($1::bytea, 'hex'), 0))`, l.Key[:]); err != nil {
				return err
			}
		}
		for _, l := range sorted {
			var recent int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM login_attempts
				WHERE key = $1 AND attempted_at > clock_timestamp() - interval '1 minute'`, l.Key[:]).Scan(&recent); err != nil {
				return err
			}
			if recent >= l.Limit {
				allowed = false
			}
		}
		if !allowed {
			return nil
		}
		for _, l := range sorted {
			if _, err := tx.Exec(ctx, `INSERT INTO login_attempts (key) VALUES ($1)`, l.Key[:]); err != nil {
				return err
			}
		}
		// Bounded cleanup keeps the table small without a separate job.
		_, err := tx.Exec(ctx, `DELETE FROM login_attempts WHERE ctid = ANY (ARRAY(
			SELECT ctid FROM login_attempts WHERE attempted_at < clock_timestamp() - interval '2 minutes' LIMIT 200))`)
		return err
	})
	return allowed, err
}
