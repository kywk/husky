-- 送到介面的固定句另存代碼與參數，供其他語言翻譯。reason 等文字欄仍是原句的唯一來源。
-- 舊版程式只更新文字欄，因此讀取時須確認保存的句子與文字欄一致，不一致就只回傳原句。
ALTER TABLE orchestration_runs ADD COLUMN reason_message jsonb;
ALTER TABLE orchestration_deployments ADD COLUMN reason_message jsonb;
ALTER TABLE orchestration_environments ADD COLUMN observation_message jsonb;
ALTER TABLE rebuild_intents ADD COLUMN scheduler_message jsonb;
ALTER TABLE deployment_line_rebuild_intents ADD COLUMN scheduler_message jsonb;
ALTER TABLE release_publish_jobs ADD COLUMN reason_message jsonb;
ALTER TABLE release_rollbacks ADD COLUMN reason_message jsonb;

CREATE FUNCTION reason_fields(p_reason text, p_message jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE WHEN p_message->>'reason' = p_reason THEN p_message ELSE jsonb_build_object('reason', p_reason) END;
$$;

-- 沒有等待時為 NULL。
CREATE FUNCTION upstream_wait_message(p_code text, p_target text) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
    SELECT jsonb_build_object('reason', CASE p_code WHEN 'upstream_unverified' THEN '等待核對 ' ELSE '等待 ' END || p_target,
                              'reasonCode', p_code, 'reasonParams', jsonb_build_object('target', p_target));
$$;

CREATE OR REPLACE VIEW orchestration_targets AS
    WITH targets AS NOT MATERIALIZED (
        SELECT b.id AS board_id, env.environment, env.upstream,
               CASE WHEN e.observed_target = mapping.target_environment THEN e.state ELSE 'unknown' END AS state,
               e.current_operation_id, e.last_success_operation_id, e.active_run_id, e.blocking_run_id,
               CASE WHEN e.observed_target = mapping.target_environment THEN e.observation_at
                    ELSE '-infinity'::timestamptz END AS observation_at, e.observation_lease_until,
               mapping.target_environment,
               COALESCE(e.observation_reason, '') AS observation_reason,
               q.list_id IS NOT NULL AS has_queue, COALESCE(q.scheduler_reason, '') AS scheduler_reason,
               p.board_id IS NOT NULL AS physical_busy,
               e.observation_message, pending.scheduler_message
          FROM boards b
          CROSS JOIN LATERAL (VALUES
              ('DEV', CASE WHEN b.dev_environment NOT IN (b.sit_environment,b.uat_environment) THEN 'SIT' END, b.dev_environment),
              ('SIT', CASE WHEN b.sit_environment <> b.uat_environment THEN 'UAT' END, b.sit_environment),
              ('UAT', NULL, b.uat_environment)
          ) AS env(environment,upstream,target_environment)
          CROSS JOIN LATERAL (SELECT env.target_environment) mapping
          LEFT JOIN orchestration_environments e ON e.board_id = b.id AND e.environment = env.environment
          LEFT JOIN orchestration_queue q ON q.board_id = b.id AND q.environment = env.environment AND q.queue_position = 1
          LEFT JOIN rebuild_intents pending ON pending.list_id = q.list_id
          LEFT JOIN orchestration_target_reservations p ON p.board_id = b.id AND p.target_environment = mapping.target_environment
    )
    SELECT own.board_id, own.environment, own.upstream, own.state, own.current_operation_id,
           own.last_success_operation_id, own.active_run_id, own.blocking_run_id, own.observation_at,
           own.observation_lease_until, own.target_environment, own.observation_reason, own.has_queue, own.scheduler_reason,
           up.current_operation_id AS upstream_operation_id,
           COALESCE(wait.message->>'reason', '') AS upstream_wait,
           wait.message AS upstream_message, own.observation_message, own.scheduler_message
      FROM targets own
      LEFT JOIN targets up ON up.board_id = own.board_id AND up.environment = own.upstream
      LEFT JOIN targets uat ON uat.board_id = own.board_id AND uat.environment = 'UAT'
      CROSS JOIN LATERAL (SELECT CASE
             WHEN up.state = 'unknown' OR (up.observation_at IS NOT NULL AND up.state IN ('empty', 'confirmed'))
                  THEN upstream_wait_message('upstream_unverified', up.environment)
             WHEN up.active_run_id IS NOT NULL OR up.has_queue OR up.blocking_run_id IS NOT NULL OR up.physical_busy
                  THEN upstream_wait_message('upstream_busy', up.environment)
             WHEN own.upstream = 'SIT' AND uat.target_environment <> own.target_environment
                  AND (uat.active_run_id IS NOT NULL OR uat.has_queue OR uat.blocking_run_id IS NOT NULL OR uat.physical_busy)
                  THEN upstream_wait_message('upstream_busy', 'SIT')
           END AS message) wait;

-- 判斷條件沿用 0013 的 orchestration_physical_upstream_wait。
CREATE FUNCTION orchestration_physical_upstream_message(p_board uuid, p_target text) RETURNS jsonb
LANGUAGE sql STABLE AS $$
    SELECT CASE
      WHEN p_target IS NULL THEN NULL
      WHEN orchestration_target_unverified(p_board, p_target) OR EXISTS (
          SELECT 1 FROM orchestration_targets t
           WHERE t.board_id = p_board AND t.target_environment = p_target
             AND (t.state = 'unknown' OR (t.observation_at IS NOT NULL AND t.state IN ('empty','confirmed')))
      ) THEN upstream_wait_message('upstream_unverified', p_target)
      WHEN EXISTS (
          SELECT 1 FROM orchestration_target_blocks block
           WHERE block.board_id = p_board AND block.target_environment = p_target
      ) OR EXISTS (
          SELECT 1 FROM orchestration_targets t JOIN orchestration_runs r ON r.id = t.blocking_run_id
           WHERE t.board_id = p_board AND t.target_environment = p_target AND r.target_environment = p_target
      ) OR EXISTS (
          SELECT 1 FROM orchestration_target_reservations p
           WHERE p.board_id = p_board AND p.target_environment = p_target
      ) OR EXISTS (
          SELECT 1 FROM orchestration_line_intents i WHERE i.board_id = p_board AND i.target_environment = p_target
      ) OR EXISTS (
          SELECT 1 FROM orchestration_targets t
           WHERE t.board_id = p_board AND t.target_environment = p_target AND (t.has_queue OR t.active_run_id IS NOT NULL)
      ) OR EXISTS (
          SELECT 1 FROM orchestration_runs r WHERE r.board_id = p_board AND r.target_environment = p_target AND r.status = 'queued'
      ) THEN upstream_wait_message('upstream_busy', p_target)
    END;
$$;

CREATE OR REPLACE FUNCTION orchestration_physical_upstream_wait(p_board uuid, p_target text) RETURNS text
LANGUAGE sql STABLE AS $$
    SELECT COALESCE(orchestration_physical_upstream_message(p_board, p_target)->>'reason', '');
$$;

CREATE OR REPLACE VIEW orchestration_physical_queue AS
    WITH work AS (
        SELECT q.board_id, t.target_environment, 'legacy'::text AS kind, q.list_id::text AS work_id,
               q.ready_at, q.first_changed_at, q.scheduler_next_at, q.list_id,
               'default'::text AS line_id, lower(q.environment) AS stage_id,
               COALESCE(t.upstream_message, wait.message, reason_fields(q.scheduler_reason, pending.scheduler_message)) AS message,
               q.queue_position = 1 AND t.active_run_id IS NULL AND t.state IN ('empty','confirmed')
                   AND t.observation_at IS NULL AND t.upstream_message IS NULL AND wait.message IS NULL AS eligible
          FROM orchestration_queue q JOIN orchestration_targets t USING (board_id, environment)
          JOIN rebuild_intents pending ON pending.list_id = q.list_id
          LEFT JOIN orchestration_targets upstream ON upstream.board_id = t.board_id AND upstream.environment = t.upstream
          CROSS JOIN LATERAL (SELECT orchestration_physical_upstream_message(t.board_id, upstream.target_environment) AS message) wait
        UNION ALL
        SELECT i.board_id, i.target_environment, 'line', i.line_id || ':' || i.stage_id || ':' || COALESCE(i.release_list_id::text, ''),
               i.ready_at, i.first_changed_at, i.scheduler_next_at, i.release_list_id, i.line_id, i.stage_id,
               COALESCE(wait.message, reason_fields(i.scheduler_reason, pending.scheduler_message)), wait.message IS NULL
          FROM orchestration_line_intents i
          JOIN deployment_line_rebuild_intents pending ON (pending.board_id, pending.line_id, pending.stage_id) =
               (i.board_id, i.line_id, i.stage_id) AND pending.release_list_id IS NOT DISTINCT FROM i.release_list_id
          CROSS JOIN LATERAL (SELECT orchestration_physical_upstream_message(i.board_id, i.upstream_environment) AS message) wait
        UNION ALL
        SELECT r.board_id, r.target_environment, 'run', r.id::text, r.queued_at, r.queued_at,
               '-infinity'::timestamptz, r.list_id, r.line_id, r.stage_id,
               COALESCE(wait.message, reason_fields(r.reason, r.reason_message)), wait.message IS NULL
          FROM orchestration_runs r
          CROSS JOIN LATERAL (SELECT orchestration_physical_upstream_message(r.board_id, orchestration_run_upstream(r)) AS message) wait
         WHERE r.status = 'queued'
    ), ranked AS (
        SELECT work.*, CASE WHEN l.priority = 'hotfix' THEN 0 ELSE 1 END AS priority_rank
          FROM work LEFT JOIN board_lists l ON l.board_id = work.board_id AND l.id = work.list_id
    )
    SELECT board_id, target_environment, kind, work_id, ready_at, first_changed_at, scheduler_next_at, list_id,
           line_id, stage_id, message->>'reason' AS reason, eligible,
           row_number() OVER (PARTITION BY board_id, target_environment
               ORDER BY eligible DESC, priority_rank, ready_at, first_changed_at, kind, work_id) AS queue_position,
           priority_rank, message AS reason_message
      FROM ranked;

CREATE OR REPLACE VIEW control_center_deployment_attempts AS
SELECT a.board_id, a.target_environment, a.operation_id, a.run_id, a.publication, a.dispatch_started_at,
       d.status, d.reason, COALESCE(d.finished_at, d.started_at) AS activity_at, d.attempt_order,
       reason_fields(d.reason, d.reason_message) AS reason_message
  FROM orchestration_dispatches a JOIN orchestration_deployments d USING (operation_id)
UNION ALL
SELECT a.board_id, a.target_environment, a.operation_id, a.run_id, true, a.dispatch_started_at,
       item.value->>'status', reason.message->>'reason',
       COALESCE(CASE WHEN pg_input_is_valid(stamp.value, 'timestamp with time zone')
                     THEN stamp.value::timestamptz END, a.closed_at, j.requested_at), item.ordinality, reason.message
  FROM release_publish_jobs j
 CROSS JOIN LATERAL jsonb_array_elements(j.deployments) WITH ORDINALITY AS item
  JOIN orchestration_dispatches a ON a.board_id = j.board_id
   AND a.operation_id = item.value->>'operationId' AND a.publication AND a.run_id::text = j.run_id
 CROSS JOIN LATERAL (SELECT COALESCE(item.value->>'finishedAt', item.value->>'startedAt') AS value) stamp
 CROSS JOIN LATERAL (SELECT CASE
     WHEN item.value->>'reason' <> '' THEN jsonb_build_object('reason', item.value->'reason',
          'reasonCode', item.value->'reasonCode', 'reasonParams', item.value->'reasonParams')
     WHEN item.ordinality = jsonb_array_length(j.deployments) THEN reason_fields(j.reason, j.reason_message)
     ELSE jsonb_build_object('reason', '') END AS message) reason
 WHERE item.value->>'status' IN ('pending','deploying','unknown','ci_failed','deployment_failed');
