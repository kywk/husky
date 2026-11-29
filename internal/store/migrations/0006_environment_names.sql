-- These columns store physical GitLab names. Existing mappings, dispatch targets
-- and observed targets must continue to identify the same external environments.
ALTER TABLE boards RENAME COLUMN qas_environment TO sit_environment;
ALTER TABLE boards RENAME COLUMN reg_environment TO uat_environment;
ALTER TABLE boards RENAME CONSTRAINT boards_qas_environment_check TO boards_sit_environment_check;
ALTER TABLE boards RENAME CONSTRAINT boards_reg_environment_check TO boards_uat_environment_check;
ALTER TABLE boards ALTER COLUMN sit_environment SET DEFAULT 'SIT',
                   ALTER COLUMN uat_environment SET DEFAULT 'UAT';

ALTER TABLE board_lists DROP CONSTRAINT board_lists_kind_check,
                        DROP CONSTRAINT board_lists_check;
ALTER TABLE orchestration_runs DROP CONSTRAINT orchestration_runs_environment_check;
ALTER TABLE orchestration_environments DROP CONSTRAINT orchestration_environments_environment_check;

UPDATE board_lists SET kind = 'sit' WHERE kind = 'qas';
UPDATE orchestration_runs
   SET environment = CASE environment WHEN 'QAS' THEN 'SIT' WHEN 'REG' THEN 'UAT' END
 WHERE environment IN ('QAS', 'REG');
UPDATE orchestration_environments
   SET environment = CASE environment WHEN 'QAS' THEN 'SIT' WHEN 'REG' THEN 'UAT' END
 WHERE environment IN ('QAS', 'REG');
UPDATE orchestration_dispatches
   SET environment = CASE environment WHEN 'QAS' THEN 'SIT' WHEN 'REG' THEN 'UAT' END
 WHERE environment IN ('QAS', 'REG');

ALTER TABLE board_lists
    ADD CONSTRAINT board_lists_kind_check CHECK (kind IN ('local', 'dev', 'sit', 'release')),
    ADD CONSTRAINT board_lists_check CHECK (CASE kind
        WHEN 'local' THEN position = 0 AND release_key IS NULL
        WHEN 'dev' THEN position = 1 AND release_key IS NULL
        WHEN 'sit' THEN position = 2 AND release_key IS NULL
        WHEN 'release' THEN position >= 3 AND release_key IS NOT NULL AND btrim(release_key) <> ''
    END);
ALTER TABLE orchestration_runs ADD CONSTRAINT orchestration_runs_environment_check
    CHECK (environment IN ('DEV', 'SIT', 'UAT'));
ALTER TABLE orchestration_environments ADD CONSTRAINT orchestration_environments_environment_check
    CHECK (environment IN ('DEV', 'SIT', 'UAT'));

UPDATE orchestration_deployments
   SET evidence = jsonb_set(evidence, '{environment}',
       CASE evidence->>'environment' WHEN 'QAS' THEN '"SIT"'::jsonb WHEN 'REG' THEN '"UAT"'::jsonb END)
 WHERE evidence->>'environment' IN ('QAS', 'REG');

ALTER TABLE release_approvals RENAME COLUMN reg_deployment TO uat_deployment;
UPDATE release_approvals SET uat_deployment = jsonb_set(uat_deployment, '{environment}', '"UAT"')
 WHERE uat_deployment->>'environment' = 'REG';

UPDATE release_publish_jobs
   SET candidate = jsonb_set(candidate - 'regDeployment', '{uatDeployment}',
       jsonb_set(candidate->'regDeployment', '{environment}', '"UAT"', false))
 WHERE candidate ? 'regDeployment';
UPDATE release_publish_jobs
   SET reason = replace(reason, '部署 REG 並核准。', '部署 UAT 並核准。')
 WHERE code IN ('candidate_changed', 'main_changed') AND reason LIKE '%部署 REG 並核准。';

UPDATE release_archives
   SET snapshot = jsonb_set(snapshot - 'regDeployment', '{uatDeployment}',
       jsonb_set(snapshot->'regDeployment', '{environment}', '"UAT"', false))
 WHERE snapshot ? 'regDeployment';

CREATE OR REPLACE VIEW orchestration_queue AS
    SELECT intents.*, COALESCE(l.release_key, '') AS release_key, target.environment,
           row_number() OVER (
               PARTITION BY intents.board_id, target.environment
               ORDER BY intents.ready_at, intents.first_changed_at, intents.list_id
           ) AS queue_position
      FROM rebuild_intents intents
      JOIN board_lists l ON l.id = intents.list_id AND l.board_id = intents.board_id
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
               q.list_id IS NOT NULL AS has_queue, COALESCE(q.scheduler_reason, '') AS scheduler_reason
          FROM boards b
          CROSS JOIN (VALUES ('DEV','SIT'), ('SIT','UAT'), ('UAT',NULL)) AS env(environment,upstream)
          CROSS JOIN LATERAL (SELECT CASE env.environment WHEN 'DEV' THEN b.dev_environment
                                  WHEN 'SIT' THEN b.sit_environment ELSE b.uat_environment END AS target_environment) mapping
          LEFT JOIN orchestration_environments e ON e.board_id = b.id AND e.environment = env.environment
          LEFT JOIN orchestration_queue q ON q.board_id = b.id AND q.environment = env.environment
                                         AND q.queue_position = 1
    )
    SELECT own.*, up.current_operation_id AS upstream_operation_id,
           CASE
             WHEN up.state = 'unknown' OR (up.observation_at IS NOT NULL AND up.state IN ('empty', 'confirmed'))
                  THEN '等待核對 ' || up.environment
             WHEN up.active_run_id IS NOT NULL OR up.has_queue OR up.blocking_run_id IS NOT NULL
                  THEN '等待 ' || up.environment
             WHEN own.environment = 'DEV'
                  AND (uat.active_run_id IS NOT NULL OR uat.has_queue OR uat.blocking_run_id IS NOT NULL)
                  THEN '等待 SIT'
             ELSE ''
           END AS upstream_wait
      FROM targets own
      LEFT JOIN targets up ON up.board_id = own.board_id AND up.environment = own.upstream
      LEFT JOIN targets uat ON uat.board_id = own.board_id AND uat.environment = 'UAT';
