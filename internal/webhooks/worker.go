package webhooks

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/metrics"
	"husky/internal/server"
	"husky/internal/store"
)

const parallelDeliveries = 4

var retryDelays = [...]time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 12 * time.Hour}

type deliveryJob struct {
	id, eventID string
	url, keyRef string
	format      string
	urlRef      string
	boardName   string
	payload     []byte
	attempt     int
	cycle       int
}

type worker struct {
	ledger    registry
	policy    outboundPolicy
	transport http.RoundTripper
}

func RegisterWorker(process *server.Worker, db *store.Store) error {
	policy, err := readPolicy(os.Getenv)
	if err != nil {
		return err
	}
	if policy.paused || len(policy.hosts) == 0 || policy.keyDir == "" {
		return nil
	}
	dialer := net.Dialer{Timeout: sendTimeout}
	w := worker{registry{db.Pool()}, policy, policy.transport(dialer.DialContext)}
	return process.RegisterJob("deployment-webhooks", w.run)
}

func (w worker) run(ctx context.Context) error {
	var slots sync.WaitGroup
	for range parallelDeliveries {
		slots.Go(func() {
			beat := metrics.Loop(ctx, 2*time.Minute)
			for ctx.Err() == nil {
				worked, err := w.step(ctx)
				beat(err)
				if err != nil && ctx.Err() == nil {
					slog.Error("process webhook delivery", "error", err)
				}
				if worked && err == nil {
					continue
				}
				timer := time.NewTimer(time.Second)
				select {
				case <-ctx.Done():
				case <-timer.C:
				}
				timer.Stop()
			}
		})
	}
	slots.Wait()
	return nil
}

func (w worker) step(ctx context.Context) (bool, error) {
	job, worked, err := w.ledger.claim(ctx)
	if err != nil || job == nil {
		return worked, err
	}
	var valid bool
	err = w.ledger.pool.QueryRow(ctx, `
		SELECT `+routeStillActive+` FROM deployment_webhook_deliveries d
		WHERE d.id = $1 AND d.attempt_count = $2 AND state = 'sending' AND lease_until > statement_timestamp()
	`, job.id, job.attempt).Scan(&valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return true, err
	}
	result := outcome{code: "endpoint_changed"}
	if valid {
		result = send(ctx, w.policy, w.transport, *job)
	}
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	return true, w.ledger.finish(ctx, *job, result)
}

const routeStillActive = `
	EXISTS (
	    SELECT 1 FROM deployment_webhook_endpoints e
	    JOIN deployment_webhook_endpoint_versions current ON (current.endpoint_id, current.revision) = (e.id, e.revision)
	    JOIN deployment_webhook_endpoint_versions pinned ON (pinned.endpoint_id, pinned.revision) = (d.endpoint_id, d.endpoint_revision)
	    JOIN deployment_webhook_events ev ON ev.id = d.event_id
	    JOIN deployment_webhook_targets t ON (t.board_id, t.target_id, t.target_environment) =
	                                           (e.board_id, e.target_id, ev.target_environment)
	    WHERE e.id = d.endpoint_id AND e.deleted_at IS NULL AND current.enabled
	      AND current.routing_revision = pinned.routing_revision
	)
`

const dueDelivery = `
	d.state IN ('pending', 'retrying', 'sending')
	AND COALESCE(d.next_attempt_at, d.lease_until) <= statement_timestamp()
	AND (d.state = 'sending' OR NOT EXISTS (
	    SELECT 1 FROM deployment_webhook_deliveries active WHERE active.endpoint_id = d.endpoint_id AND active.state = 'sending'
	))
`

func (s registry) claim(ctx context.Context) (*deliveryJob, bool, error) {
	var job *deliveryJob
	var worked bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `
			SELECT d.id FROM deployment_webhook_deliveries d
			JOIN deployment_webhook_endpoints e ON e.id = d.endpoint_id
			WHERE `+dueDelivery+`
			ORDER BY COALESCE(d.next_attempt_at, d.lease_until), d.id
			LIMIT 1 FOR UPDATE OF e, d SKIP LOCKED
		`).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// Recheck after taking the endpoint lock, in case another worker just
		// started an attempt for a different delivery to the same endpoint.
		item := deliveryJob{id: id}
		var valid bool
		var leaseUntil *time.Time
		err = tx.QueryRow(ctx, `
			SELECT d.event_id, pinned.url, pinned.signing_key_ref, ev.payload::text, d.attempt_count, d.cycle_attempts,
			       d.lease_until, pinned.format, pinned.url_ref, board.name, `+routeStillActive+`
			FROM deployment_webhook_deliveries d
			JOIN deployment_webhook_events ev ON ev.id = d.event_id
			JOIN boards board ON board.id = ev.board_id
			JOIN deployment_webhook_endpoint_versions pinned
			  ON (pinned.endpoint_id, pinned.revision) = (d.endpoint_id, d.endpoint_revision)
			WHERE d.id = $1 AND `+dueDelivery, id).
			Scan(&item.eventID, &item.url, &item.keyRef, &item.payload, &item.attempt, &item.cycle, &leaseUntil, &item.format, &item.urlRef, &item.boardName, &valid)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		worked = true
		if leaseUntil != nil {
			return saveOutcome(ctx, tx, item, valid, leaseUntil, outcome{code: "lease_expired", retry: true})
		}
		if !valid {
			_, err := tx.Exec(ctx, `UPDATE deployment_webhook_deliveries SET state = 'cancelled',
				next_attempt_at = NULL, last_error_code = 'endpoint_changed' WHERE id = $1`, id)
			return err
		}
		err = tx.QueryRow(ctx, `
			WITH claimed AS (
			    UPDATE deployment_webhook_deliveries
			    SET state = 'sending', attempt_count = attempt_count + 1, cycle_attempts = cycle_attempts + 1,
			        last_attempt_at = statement_timestamp(), next_attempt_at = NULL, lease_until = statement_timestamp() + interval '30 seconds'
			    WHERE id = $1 RETURNING id, attempt_count, cycle_attempts, last_attempt_at
			), audit AS (
			    INSERT INTO deployment_webhook_attempts (delivery_id, attempt_number, started_at)
			    SELECT id, attempt_count, last_attempt_at FROM claimed
			)
			SELECT attempt_count, cycle_attempts FROM claimed
		`, id).Scan(&item.attempt, &item.cycle)
		job = &item
		return err
	})
	return job, worked, err
}

func (s registry) finish(ctx context.Context, job deliveryJob, result outcome) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var valid bool
		err := tx.QueryRow(ctx, `
			SELECT `+routeStillActive+` FROM deployment_webhook_deliveries d
			WHERE d.id = $1 AND d.attempt_count = $2 AND state = 'sending' AND lease_until > statement_timestamp()
			FOR UPDATE OF d
		`, job.id, job.attempt).Scan(&valid)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return saveOutcome(ctx, tx, job, valid, nil, result)
	})
}

func saveOutcome(ctx context.Context, tx pgx.Tx, job deliveryJob, routeActive bool, base *time.Time, result outcome) error {
	state := "failed"
	var delay int
	switch {
	case result.code == "":
		state = "delivered"
	case !routeActive || result.code == "endpoint_changed":
		state = "cancelled"
	case result.retry && job.cycle <= len(retryDelays):
		state = "retrying"
		delay = int(retryDelays[job.cycle-1].Seconds())
	}
	_, err := tx.Exec(ctx, `
		WITH audit AS (
		    UPDATE deployment_webhook_attempts SET finished_at = statement_timestamp(), http_status = $3, error_code = NULLIF($4, '')
		    WHERE delivery_id = $1 AND attempt_number = $2
		)
		UPDATE deployment_webhook_deliveries SET state = $5, lease_until = NULL, last_http_status = $3,
		       last_error_code = NULLIF($4, ''), next_attempt_at = CASE WHEN $6::int > 0
		           THEN COALESCE($7::timestamptz, statement_timestamp()) + make_interval(secs => $6::int) END
		WHERE id = $1
	`, job.id, job.attempt, result.httpStatus, result.code, state, delay, base)
	return err
}
