-- A failed configured run releases the target for replacement work, but its
-- dependents must wait for a newly confirmed physical deployment.
CREATE TABLE orchestration_target_blocks (
    board_id uuid NOT NULL,
    target_environment text NOT NULL CHECK (target_environment <> ''),
    run_id uuid NOT NULL,
    PRIMARY KEY (board_id, target_environment),
    FOREIGN KEY (board_id, run_id) REFERENCES orchestration_runs (board_id, id)
);

WITH failures AS (
    SELECT r.board_id, r.target_environment, r.id, GREATEST(r.created_at, (
        SELECT max(d.finished_at)
          FROM orchestration_dispatches a JOIN orchestration_deployments d USING (operation_id)
         WHERE a.run_id = r.id AND NOT a.publication AND d.status IN ('ci_failed','deployment_failed')
    )) AS failed_at
    FROM orchestration_runs r
    WHERE r.line_id IS NOT NULL AND (r.status = 'failed' OR (r.status = 'blocked' AND EXISTS (
        SELECT 1 FROM orchestration_merge_steps m
         WHERE m.run_id = r.id AND m.status IN ('conflict','missing_branch')
    )))
)
INSERT INTO orchestration_target_blocks (board_id, target_environment, run_id)
SELECT DISTINCT ON (f.board_id, f.target_environment) f.board_id, f.target_environment, f.id
  FROM failures f
 WHERE NOT EXISTS (
     SELECT 1 FROM orchestration_physical_versions v JOIN orchestration_deployments d USING (operation_id)
      WHERE (v.board_id, v.target_environment) = (f.board_id, f.target_environment) AND d.finished_at >= f.failed_at
 )
 ORDER BY f.board_id, f.target_environment, f.failed_at DESC, f.id DESC;

CREATE FUNCTION orchestration_target_unverified(p_board uuid, p_target text) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM orchestration_dispatches a
        JOIN orchestration_deployments d USING (operation_id)
        JOIN orchestration_runs r ON r.board_id = a.board_id AND r.id = a.run_id
         WHERE a.board_id = p_board AND a.target_environment = p_target AND NOT a.publication
           AND r.line_id IS NOT NULL AND d.status = 'deployment_failed'
           AND d.attempt_order > COALESCE((
               SELECT current_attempt.attempt_order
                 FROM orchestration_physical_versions v JOIN orchestration_deployments current_attempt USING (operation_id)
                WHERE v.board_id = p_board AND v.target_environment = p_target
           ), 0)
    );
$$;

CREATE FUNCTION orchestration_physical_upstream_wait(p_board uuid, p_target text) RETURNS text
LANGUAGE sql STABLE AS $$
    SELECT CASE
      WHEN p_target IS NULL THEN ''
      WHEN orchestration_target_unverified(p_board, p_target) OR EXISTS (
          SELECT 1 FROM orchestration_targets t
           WHERE t.board_id = p_board AND t.target_environment = p_target
             AND (t.state = 'unknown' OR (t.observation_at IS NOT NULL AND t.state IN ('empty','confirmed')))
      ) THEN '等待核對 ' || p_target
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
      ) THEN '等待 ' || p_target
      ELSE ''
    END;
$$;

CREATE FUNCTION orchestration_run_upstream(run orchestration_runs) RETURNS text LANGUAGE sql STABLE AS $$
    SELECT CASE
      WHEN run.line_id IS NULL THEN (
          SELECT upstream.target_environment
            FROM orchestration_targets own JOIN orchestration_targets upstream
              ON upstream.board_id = own.board_id AND upstream.environment = own.upstream
           WHERE own.board_id = run.board_id AND own.environment = run.environment
      )
      WHEN run.candidate_run_id IS NULL AND run.list_id IS NULL THEN (
          SELECT upstream.target_environment
            FROM deployment_line_configs config
            CROSS JOIN LATERAL jsonb_array_elements(config.topology->'lines') AS line
            CROSS JOIN LATERAL jsonb_array_elements(line->'stages') AS stage
            JOIN orchestration_line_target_names upstream ON (upstream.board_id, upstream.config_revision, upstream.target_id)
              = (config.board_id, config.revision, stage->>'upstreamTargetId')
           WHERE (config.board_id, config.revision, line->>'id', stage->>'id') =
                 (run.board_id, run.config_revision, run.line_id, run.stage_id)
      )
    END;
$$;

CREATE OR REPLACE VIEW orchestration_physical_queue AS
    WITH work AS (
        SELECT q.board_id, t.target_environment, 'legacy'::text AS kind, q.list_id::text AS work_id,
               q.ready_at, q.first_changed_at, q.scheduler_next_at, q.list_id,
               'default'::text AS line_id, lower(q.environment) AS stage_id,
               COALESCE(NULLIF(t.upstream_wait, ''), NULLIF(wait.reason, ''), q.scheduler_reason) AS reason,
               q.queue_position = 1 AND t.active_run_id IS NULL AND t.state IN ('empty','confirmed')
                   AND t.observation_at IS NULL AND t.upstream_wait = '' AND wait.reason = '' AS eligible
          FROM orchestration_queue q JOIN orchestration_targets t USING (board_id, environment)
          LEFT JOIN orchestration_targets upstream ON upstream.board_id = t.board_id AND upstream.environment = t.upstream
          CROSS JOIN LATERAL (SELECT orchestration_physical_upstream_wait(t.board_id, upstream.target_environment) AS reason) wait
        UNION ALL
        SELECT i.board_id, i.target_environment, 'line', i.line_id || ':' || i.stage_id || ':' || COALESCE(i.release_list_id::text, ''),
               i.ready_at, i.first_changed_at, i.scheduler_next_at, i.release_list_id, i.line_id, i.stage_id,
               COALESCE(NULLIF(wait.reason, ''), i.scheduler_reason), wait.reason = ''
          FROM orchestration_line_intents i
          CROSS JOIN LATERAL (SELECT orchestration_physical_upstream_wait(i.board_id, i.upstream_environment) AS reason) wait
        UNION ALL
        SELECT r.board_id, r.target_environment, 'run', r.id::text, r.queued_at, r.queued_at,
               '-infinity'::timestamptz, r.list_id, r.line_id, r.stage_id,
               COALESCE(NULLIF(wait.reason, ''), r.reason), wait.reason = ''
          FROM orchestration_runs r
          CROSS JOIN LATERAL (SELECT orchestration_physical_upstream_wait(r.board_id, orchestration_run_upstream(r)) AS reason) wait
         WHERE r.status = 'queued'
    )
    SELECT work.*, row_number() OVER (PARTITION BY board_id, target_environment
               ORDER BY eligible DESC, ready_at, first_changed_at, kind, work_id) AS queue_position
      FROM work;
