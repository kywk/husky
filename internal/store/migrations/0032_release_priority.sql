-- Hotfix 批次只影響排隊順序；組版、驗收、核准與發版規則不變。
ALTER TABLE board_lists ADD COLUMN priority text NOT NULL DEFAULT 'normal'
    CONSTRAINT board_lists_priority_check CHECK (priority IN ('normal', 'hotfix') AND (priority = 'normal' OR kind = 'release'));

-- priority_rank 數值小者先行，認領查詢以相同欄位排序。
CREATE OR REPLACE VIEW orchestration_queue AS
    SELECT intents.*, COALESCE(l.release_key, '') AS release_key, target.environment,
           row_number() OVER (PARTITION BY intents.board_id, target.environment
               ORDER BY l.priority <> 'hotfix', intents.ready_at, intents.first_changed_at, intents.list_id) AS queue_position,
           (l.priority <> 'hotfix')::int AS priority_rank
      FROM rebuild_intents intents
      JOIN board_lists l ON l.id = intents.list_id AND l.board_id = intents.board_id
      JOIN orchestration_legacy_bindings legacy ON legacy.list_id = l.id
      JOIN deployment_line_automatic_stages auto ON (auto.board_id, auto.line_id, auto.stage_id) =
           (legacy.board_id, legacy.line_id, legacy.stage_id)
      CROSS JOIN LATERAL (SELECT CASE l.kind WHEN 'release' THEN 'UAT'
                                 WHEN 'sit' THEN 'SIT' WHEN 'dev' THEN 'DEV' END AS environment) target
     WHERE l.archived_at IS NULL AND target.environment IS NOT NULL;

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
    ), ranked AS (
        SELECT work.*, CASE WHEN l.priority = 'hotfix' THEN 0 ELSE 1 END AS priority_rank
          FROM work LEFT JOIN board_lists l ON l.board_id = work.board_id AND l.id = work.list_id
    )
    SELECT board_id, target_environment, kind, work_id, ready_at, first_changed_at, scheduler_next_at, list_id,
           line_id, stage_id, reason, eligible,
           row_number() OVER (PARTITION BY board_id, target_environment
               ORDER BY eligible DESC, priority_rank, ready_at, first_changed_at, kind, work_id) AS queue_position,
           priority_rank
      FROM ranked;
