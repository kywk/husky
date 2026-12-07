package metrics

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// 到期工作：已可執行、目前沒有有效租約；年齡自到期時間起算。
const queueQuery = `
WITH due(queue, due_at) AS (
    SELECT 'gitlab_scan', next_scan_at FROM gitlab_sync_state
     WHERE next_scan_at <= statement_timestamp() AND (lease_until IS NULL OR lease_until <= statement_timestamp())
    UNION ALL
    SELECT 'gitlab_events', next_attempt_at FROM gitlab_event_inbox
     WHERE processed_at IS NULL AND next_attempt_at <= statement_timestamp()
    UNION ALL
    -- 以 ready_at 起算，排程器因 GitLab 讀取失敗而延後時年齡仍持續累加。
    SELECT 'deployment_schedule', q.ready_at FROM orchestration_physical_queue q
     WHERE q.eligible AND q.ready_at <= statement_timestamp()
       AND NOT EXISTS (SELECT 1 FROM orchestration_target_reservations p
                        WHERE p.board_id = q.board_id AND p.target_environment = q.target_environment)
    UNION ALL
    SELECT 'deployment_runs', next_action_at FROM orchestration_runs
     WHERE next_action_at <= statement_timestamp() AND (lease_until IS NULL OR lease_until <= statement_timestamp())
    UNION ALL
    SELECT 'release', next_attempt_at FROM release_publish_jobs
     WHERE next_attempt_at <= statement_timestamp() AND (lease_until IS NULL OR lease_until <= statement_timestamp())
       AND phase NOT IN ('complete', 'revalidation_required')
    UNION ALL
    SELECT 'release', next_attempt_at FROM release_rollbacks
     WHERE next_attempt_at <= statement_timestamp() AND (lease_until IS NULL OR lease_until <= statement_timestamp())
    UNION ALL
    SELECT 'webhook_deliveries', COALESCE(next_attempt_at, lease_until) FROM deployment_webhook_deliveries
     WHERE state IN ('pending', 'retrying', 'sending')
       AND COALESCE(next_attempt_at, lease_until) <= statement_timestamp()
)
SELECT names.queue, count(due.due_at)::float8,
       COALESCE(EXTRACT(EPOCH FROM statement_timestamp() - min(due.due_at)), 0)::float8
  FROM unnest(ARRAY['gitlab_scan', 'gitlab_events', 'deployment_schedule', 'deployment_runs',
                    'release', 'webhook_deliveries']) WITH ORDINALITY AS names(queue, position)
  LEFT JOIN due ON due.queue = names.queue
 GROUP BY names.queue, names.position
 ORDER BY names.position`

const releaseQuery = `
SELECT names.phase, count(j.id)::float8,
       count(j.id) FILTER (WHERE j.next_attempt_at IS NULL
                             AND j.phase NOT IN ('complete', 'revalidation_required', 'abandoned'))::float8
  FROM unnest(ARRAY['queued', 'applying_main', 'main_applied', 'deploying', 'archiving', 'complete',
                    'revalidation_required', 'abandoned']) WITH ORDINALITY AS names(phase, position)
  LEFT JOIN release_publish_jobs j ON j.phase = names.phase
 GROUP BY names.phase, names.position
 ORDER BY names.position`

const deliveryQuery = `
SELECT names.state, count(d.id)::float8
  FROM unnest(ARRAY['pending', 'sending', 'retrying', 'failed']) WITH ORDINALITY AS names(state, position)
  LEFT JOIN deployment_webhook_deliveries d ON d.state = names.state
 GROUP BY names.state, names.position
 ORDER BY names.position`

func collectDatabase(ctx context.Context, pool *pgxpool.Pool) ([]family, error) {
	due := family{name: "husky_queue_due_jobs", help: "到期但尚未被領取的工作數。", label: "queue"}
	age := family{name: "husky_queue_oldest_due_age_seconds", help: "最舊到期工作已等待的秒數。", label: "queue"}
	if err := scan(ctx, pool, queueQuery, &due, &age); err != nil {
		return nil, err
	}
	releases := family{name: "husky_release_jobs", help: "各階段的發版工作數。", label: "phase"}
	paused := family{name: "husky_release_jobs_paused", help: "停下等待人工處理的未結束發版工作數。", label: "phase"}
	if err := scan(ctx, pool, releaseQuery, &releases, &paused); err != nil {
		return nil, err
	}
	deliveries := family{name: "husky_webhook_deliveries", help: "部署通知投遞數，依狀態。", label: "state"}
	if err := scan(ctx, pool, deliveryQuery, &deliveries); err != nil {
		return nil, err
	}
	return []family{due, age, releases, paused, deliveries}, nil
}

// scan 讀取「標籤值、數值...」的結果列，各數值欄依序填入 families。
func scan(ctx context.Context, pool *pgxpool.Pool, query string, families ...*family) error {
	rows, err := pool.Query(ctx, query)
	if err != nil {
		return err
	}
	var label string
	values := make([]float64, len(families))
	targets := []any{&label}
	for i := range values {
		targets = append(targets, &values[i])
	}
	_, err = pgx.ForEachRow(rows, targets, func() error {
		for i, f := range families {
			f.samples = append(f.samples, sample{label, values[i]})
		}
		return nil
	})
	return err
}
