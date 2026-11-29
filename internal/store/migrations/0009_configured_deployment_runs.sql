ALTER TABLE orchestration_runs
    ALTER COLUMN list_id DROP NOT NULL,
    DROP CONSTRAINT orchestration_runs_environment_check,
    DROP CONSTRAINT orchestration_runs_status_check,
    ADD COLUMN line_id text,
    ADD COLUMN stage_id text,
    ADD COLUMN target_id text,
    ADD COLUMN source_revision bigint,
    ADD COLUMN candidate_run_id uuid,
    ADD COLUMN artifact_id text NOT NULL DEFAULT '',
    ADD COLUMN queued_at timestamptz,
    ADD FOREIGN KEY (board_id, candidate_run_id) REFERENCES orchestration_runs (board_id, id),
    ADD CHECK (candidate_run_id IS NULL OR (line_id IS NOT NULL AND candidate_run_id <> id AND artifact_id <> '')),
    ADD CHECK ((status = 'queued') = (queued_at IS NOT NULL)),
    ADD CHECK (status IN ('queued', 'merging', 'blocked', 'deploying', 'awaiting_reconciliation',
                          'ref_sync_pending', 'succeeded', 'failed', 'superseded')),
    ADD CHECK (CASE WHEN line_id IS NULL THEN
        list_id IS NOT NULL AND environment IN ('DEV', 'SIT', 'UAT') AND stage_id IS NULL AND target_id IS NULL
    ELSE stage_id IS NOT NULL AND target_id IS NOT NULL AND target_environment <> '' AND config_revision IS NOT NULL
    END);

DROP INDEX orchestration_runs_active;
CREATE UNIQUE INDEX orchestration_runs_active_legacy ON orchestration_runs (board_id, environment)
 WHERE line_id IS NULL AND status IN ('merging', 'deploying', 'awaiting_reconciliation', 'ref_sync_pending');
CREATE UNIQUE INDEX orchestration_runs_fanout ON orchestration_runs (board_id, candidate_run_id, target_environment)
 WHERE candidate_run_id IS NOT NULL;
CREATE INDEX orchestration_runs_line_history ON orchestration_runs (board_id, line_id, stage_id, created_at DESC);
CREATE INDEX orchestration_runs_target_history ON orchestration_runs (board_id, target_environment, created_at DESC);
CREATE INDEX orchestration_runs_target_queue ON orchestration_runs (queued_at, board_id, target_environment)
 WHERE status = 'queued';

ALTER TABLE orchestration_deployments ADD COLUMN attempt_order bigint GENERATED ALWAYS AS IDENTITY;
CREATE INDEX orchestration_dispatches_physical_target ON orchestration_dispatches (board_id, target_environment);

ALTER TABLE deployment_line_rebuild_intents
    ADD COLUMN scheduler_generation bigint NOT NULL DEFAULT 0,
    ADD COLUMN scheduler_next_at timestamptz NOT NULL DEFAULT '-infinity',
    ADD COLUMN scheduler_reason text NOT NULL DEFAULT '';

CREATE VIEW orchestration_line_target_names AS
    SELECT c.board_id, c.revision AS config_revision, target->>'id' AS target_id,
           target->>'environment' AS target_environment,
           EXISTS (SELECT 1 FROM jsonb_array_elements(c.topology->'lines') line
                          CROSS JOIN LATERAL jsonb_array_elements(line->'stages') stage
                    WHERE stage->>'kind' = 'release' AND stage->>'targetId' = target->>'id') AS release_target
      FROM deployment_line_configs c CROSS JOIN LATERAL jsonb_array_elements(c.topology->'targets') target;

-- A default destination can continue to use its original list worker while its
-- configuration and assignments still describe the same composition.
CREATE VIEW orchestration_legacy_bindings AS
    SELECT d.board_id, d.list_id, d.line_id, d.stage_id, d.release_list_id, target.target_id
      FROM deployment_line_legacy_destinations d JOIN boards b ON b.id = d.board_id
      JOIN deployment_line_stages s ON (s.board_id, s.line_id, s.stage_id) = (d.board_id, d.line_id, d.stage_id)
      JOIN orchestration_line_target_names target ON (target.board_id, target.config_revision, target.target_id)
           = (s.board_id, s.config_revision, s.target_id)
      LEFT JOIN orchestration_line_target_names upstream ON (upstream.board_id, upstream.config_revision, upstream.target_id)
           = (s.board_id, s.config_revision, s.upstream_target_id)
     WHERE d.line_id = 'default' AND d.stage_id IN ('dev','sit','uat')
       AND NOT target.release_target
       AND (s.config_revision = 1 OR (target.target_environment = CASE d.stage_id
           WHEN 'dev' THEN b.dev_environment WHEN 'sit' THEN b.sit_environment ELSE b.uat_environment END
       AND upstream.target_environment IS NOT DISTINCT FROM CASE
           WHEN d.stage_id = 'dev' AND b.dev_environment NOT IN (b.sit_environment, b.uat_environment) THEN b.sit_environment
           WHEN d.stage_id = 'sit' AND b.sit_environment <> b.uat_environment THEN b.uat_environment
       END))
       AND NOT EXISTS (SELECT 1 FROM deployment_line_assignments a
                        WHERE (a.board_id, a.line_id, a.stage_id) = (d.board_id, d.line_id, d.stage_id)
                          AND a.release_list_id IS NOT DISTINCT FROM d.release_list_id AND a.legacy_list_id IS NULL);

CREATE OR REPLACE VIEW orchestration_queue AS
    SELECT intents.*, COALESCE(l.release_key, '') AS release_key, target.environment,
           row_number() OVER (PARTITION BY intents.board_id, target.environment
               ORDER BY intents.ready_at, intents.first_changed_at, intents.list_id) AS queue_position
      FROM rebuild_intents intents
      JOIN board_lists l ON l.id = intents.list_id AND l.board_id = intents.board_id
      JOIN orchestration_legacy_bindings legacy ON legacy.list_id = l.id
      CROSS JOIN LATERAL (SELECT CASE l.kind WHEN 'release' THEN 'UAT'
                                 WHEN 'sit' THEN 'SIT' WHEN 'dev' THEN 'DEV' END AS environment) target
     WHERE l.archived_at IS NULL AND target.environment IS NOT NULL;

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
               p.board_id IS NOT NULL AS physical_busy
          FROM boards b
          CROSS JOIN LATERAL (VALUES
              ('DEV', CASE WHEN b.dev_environment NOT IN (b.sit_environment,b.uat_environment) THEN 'SIT' END, b.dev_environment),
              ('SIT', CASE WHEN b.sit_environment <> b.uat_environment THEN 'UAT' END, b.sit_environment),
              ('UAT', NULL, b.uat_environment)
          ) AS env(environment,upstream,target_environment)
          CROSS JOIN LATERAL (SELECT env.target_environment) mapping
          LEFT JOIN orchestration_environments e ON e.board_id = b.id AND e.environment = env.environment
          LEFT JOIN orchestration_queue q ON q.board_id = b.id AND q.environment = env.environment AND q.queue_position = 1
          LEFT JOIN orchestration_target_reservations p ON p.board_id = b.id AND p.target_environment = mapping.target_environment
    )
    SELECT own.board_id, own.environment, own.upstream, own.state, own.current_operation_id,
           own.last_success_operation_id, own.active_run_id, own.blocking_run_id, own.observation_at,
           own.observation_lease_until, own.target_environment, own.observation_reason, own.has_queue, own.scheduler_reason,
           up.current_operation_id AS upstream_operation_id,
           CASE
             WHEN up.state = 'unknown' OR (up.observation_at IS NOT NULL AND up.state IN ('empty', 'confirmed'))
                  THEN '等待核對 ' || up.environment
             WHEN up.active_run_id IS NOT NULL OR up.has_queue OR up.blocking_run_id IS NOT NULL OR up.physical_busy
                  THEN '等待 ' || up.environment
             WHEN own.upstream = 'SIT' AND uat.target_environment <> own.target_environment
                  AND (uat.active_run_id IS NOT NULL OR uat.has_queue OR uat.blocking_run_id IS NOT NULL OR uat.physical_busy)
                  THEN '等待 SIT'
             ELSE ''
           END AS upstream_wait
      FROM targets own
      LEFT JOIN targets up ON up.board_id = own.board_id AND up.environment = own.upstream
      LEFT JOIN targets uat ON uat.board_id = own.board_id AND uat.environment = 'UAT';

CREATE VIEW orchestration_line_intents AS
    SELECT i.*, target.target_environment, upstream.target_environment AS upstream_environment,
           target.release_target OR target.target_environment = b.production_environment OR EXISTS (
               SELECT 1 FROM orchestration_line_target_names current_target
                WHERE (current_target.board_id, current_target.config_revision, current_target.target_environment) =
                      (b.id, b.lines_config_revision, target.target_environment) AND current_target.release_target
           ) AS release_target
      FROM deployment_line_rebuild_intents i JOIN boards b ON b.id = i.board_id
      JOIN deployment_line_configs config ON (config.board_id, config.revision) = (i.board_id, i.config_revision)
      JOIN orchestration_line_target_names target ON (target.board_id, target.config_revision, target.target_id) =
           (i.board_id, i.config_revision, i.target_id)
      CROSS JOIN LATERAL jsonb_array_elements(config.topology->'lines') AS line
      CROSS JOIN LATERAL jsonb_array_elements(line->'stages') AS stage
      LEFT JOIN orchestration_line_target_names upstream ON (upstream.board_id, upstream.config_revision, upstream.target_id) =
           (i.board_id, i.config_revision, stage->>'upstreamTargetId') AND i.release_list_id IS NULL
     WHERE (line->>'id', stage->>'id', stage->>'kind', stage->>'targetId') = (i.line_id, i.stage_id, 'deploy', i.target_id)
       AND NOT EXISTS (SELECT 1 FROM orchestration_legacy_bindings legacy
                        WHERE (legacy.board_id, legacy.line_id, legacy.stage_id) = (i.board_id, i.line_id, i.stage_id)
                          AND legacy.release_list_id IS NOT DISTINCT FROM i.release_list_id);

CREATE VIEW orchestration_physical_queue AS
    WITH work AS (
        SELECT q.board_id, t.target_environment, 'legacy'::text AS kind, q.list_id::text AS work_id,
               q.ready_at, q.first_changed_at, q.scheduler_next_at, q.list_id,
               'default'::text AS line_id, lower(q.environment) AS stage_id,
               COALESCE(NULLIF(t.upstream_wait, ''), q.scheduler_reason) AS reason,
               q.queue_position = 1 AND t.active_run_id IS NULL AND t.state IN ('empty','confirmed')
                   AND t.observation_at IS NULL AND t.upstream_wait = '' AS eligible
          FROM orchestration_queue q JOIN orchestration_targets t USING (board_id, environment)
        UNION ALL
        SELECT i.board_id, i.target_environment, 'line', i.line_id || ':' || i.stage_id || ':' || COALESCE(i.release_list_id::text, ''),
               i.ready_at, i.first_changed_at, i.scheduler_next_at, i.release_list_id, i.line_id, i.stage_id, i.scheduler_reason,
           NOT EXISTS (SELECT 1 FROM orchestration_target_reservations p
                            WHERE p.board_id = i.board_id AND p.target_environment = i.upstream_environment)
           AND NOT EXISTS (SELECT 1 FROM orchestration_line_intents upstream
                            WHERE upstream.board_id = i.board_id AND upstream.target_environment = i.upstream_environment)
           AND NOT EXISTS (SELECT 1 FROM orchestration_targets upstream
                            WHERE upstream.board_id = i.board_id AND upstream.target_environment = i.upstream_environment
                              AND (upstream.has_queue OR upstream.active_run_id IS NOT NULL))
           AND NOT EXISTS (SELECT 1 FROM orchestration_runs upstream
                            WHERE upstream.board_id = i.board_id AND upstream.target_environment = i.upstream_environment
                              AND upstream.status = 'queued')
          FROM orchestration_line_intents i
        UNION ALL
        SELECT r.board_id, r.target_environment, 'run', r.id::text, r.queued_at, r.queued_at,
               '-infinity'::timestamptz, r.list_id, r.line_id, r.stage_id, r.reason, true
          FROM orchestration_runs r WHERE r.status = 'queued'
    )
    SELECT work.*, row_number() OVER (PARTITION BY board_id, target_environment
               ORDER BY eligible DESC, ready_at, first_changed_at, kind, work_id) AS queue_position
      FROM work;

CREATE OR REPLACE VIEW orchestration_versions AS
    SELECT request.operation_id, request.board_id, request.environment, request.target_environment, d.deployment_id,
           d.evidence || jsonb_build_object('runId', r.id, 'listId', r.list_id, 'releaseKey', r.release_key,
               'candidateId', COALESCE(r.candidate_run_id, r.id),
               'lineId', COALESCE(r.line_id, 'default'),
               'stageId', CASE WHEN request.publication THEN COALESCE(batch.release_stage_id, 'release')
                               ELSE COALESCE(r.stage_id, lower(r.environment)) END) AS version
      FROM orchestration_dispatches request JOIN orchestration_deployments d USING (operation_id)
      JOIN orchestration_runs r ON r.id = request.run_id
      LEFT JOIN deployment_line_release_batches batch ON (batch.board_id, batch.list_id) = (r.board_id, r.list_id)
     WHERE d.status = 'succeeded';
