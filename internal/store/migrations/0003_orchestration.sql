-- The board row serializes changes to its intents, environments and execution state.
CREATE SEQUENCE orchestration_intent_claims;

ALTER TABLE rebuild_intents
    ADD COLUMN scheduler_generation bigint NOT NULL DEFAULT 0,
    ADD COLUMN scheduler_next_at timestamptz NOT NULL DEFAULT '-infinity',
    ADD COLUMN scheduler_reason text NOT NULL DEFAULT '';

CREATE TABLE orchestration_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id uuid NOT NULL REFERENCES boards(id),
    list_id uuid NOT NULL,
    release_key text NOT NULL DEFAULT '',
    environment text NOT NULL CHECK (environment IN ('DEV', 'QAS', 'REG')),
    created_at timestamptz NOT NULL,
    snapshot jsonb NOT NULL,
    base_ref text NOT NULL,
    preview_ref text NOT NULL UNIQUE,
    candidate_sha text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN (
        'merging', 'blocked', 'deploying', 'awaiting_reconciliation',
        'ref_sync_pending', 'succeeded', 'failed', 'superseded'
    )),
    reason text NOT NULL DEFAULT '',
    next_action_at timestamptz,
    lease_generation bigint NOT NULL DEFAULT 0,
    lease_until timestamptz,
    fixed_ref_expected_sha text,
    UNIQUE (board_id, id),
    FOREIGN KEY (board_id, list_id) REFERENCES board_lists(board_id, id)
);

CREATE INDEX orchestration_runs_history ON orchestration_runs (board_id, created_at DESC, id DESC);
CREATE INDEX orchestration_runs_due ON orchestration_runs (next_action_at, id) WHERE next_action_at IS NOT NULL;
CREATE UNIQUE INDEX orchestration_runs_active
    ON orchestration_runs (board_id, environment) WHERE status IN (
        'merging', 'deploying', 'awaiting_reconciliation', 'ref_sync_pending'
    );

CREATE TABLE orchestration_merge_steps (
    run_id uuid NOT NULL REFERENCES orchestration_runs(id),
    ordinal integer NOT NULL CHECK (ordinal >= 0),
    kind text NOT NULL CHECK (kind IN ('upstream', 'card')),
    card_id uuid,
    input_sha text NOT NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN (
        'pending', 'merged', 'conflict', 'missing_branch', 'failed'
    )),
    result_sha text NOT NULL DEFAULT '',
    conflict_files text[] NOT NULL DEFAULT '{}',
    PRIMARY KEY (run_id, ordinal),
    CHECK ((kind = 'card') = (card_id IS NOT NULL))
);

CREATE INDEX orchestration_merge_steps_card ON orchestration_merge_steps (card_id, run_id) WHERE card_id IS NOT NULL;

-- The immutable request and mutable dispatch claim are shared by REG and production.
CREATE TABLE orchestration_dispatches (
    operation_id text PRIMARY KEY,
    board_id uuid NOT NULL,
    run_id uuid NOT NULL,
    candidate_ref text NOT NULL CHECK (candidate_ref <> ''),
    candidate_sha text NOT NULL CHECK (candidate_sha <> ''),
    environment text NOT NULL CHECK (environment <> ''),
    artifact_id text NOT NULL DEFAULT '',
    target_environment text NOT NULL,
    dispatch_started_at timestamptz,
    closed_at timestamptz,
    UNIQUE (board_id, operation_id),
    FOREIGN KEY (board_id, run_id) REFERENCES orchestration_runs(board_id, id)
);

CREATE INDEX orchestration_dispatches_run ON orchestration_dispatches (run_id);

CREATE TABLE orchestration_deployments (
    operation_id text PRIMARY KEY REFERENCES orchestration_dispatches(operation_id),
    status text NOT NULL CHECK (status IN (
        'pending', 'deploying', 'unknown', 'ci_failed', 'deployment_failed', 'succeeded'
    )),
    started_at timestamptz NOT NULL,
    finished_at timestamptz,
    pipeline_id text NOT NULL DEFAULT '',
    pipeline_url text NOT NULL DEFAULT '',
    deployment_id text NOT NULL DEFAULT '',
    evidence jsonb,
    reason text NOT NULL DEFAULT '',
    CHECK ((status = 'succeeded') = (evidence IS NOT NULL))
);

CREATE INDEX orchestration_deployments_pipeline ON orchestration_deployments (pipeline_id) WHERE pipeline_id <> '';
CREATE INDEX orchestration_deployments_evidence ON orchestration_deployments (deployment_id) WHERE evidence IS NOT NULL;

CREATE TABLE orchestration_environments (
    board_id uuid NOT NULL REFERENCES boards(id),
    environment text NOT NULL CHECK (environment IN ('DEV', 'QAS', 'REG')),
    state text NOT NULL DEFAULT 'unknown' CHECK (state IN ('empty', 'confirmed', 'deploying', 'unknown')),
    current_operation_id text,
    last_success_operation_id text,
    active_run_id uuid,
    blocking_run_id uuid,
    observed_target text NOT NULL DEFAULT '',
    observation_at timestamptz DEFAULT '-infinity',
    observation_generation bigint NOT NULL DEFAULT 0,
    observation_lease_until timestamptz,
    observation_reason text NOT NULL DEFAULT '',
    PRIMARY KEY (board_id, environment),
    FOREIGN KEY (board_id, current_operation_id) REFERENCES orchestration_dispatches(board_id, operation_id),
    FOREIGN KEY (board_id, last_success_operation_id) REFERENCES orchestration_dispatches(board_id, operation_id),
    FOREIGN KEY (board_id, active_run_id) REFERENCES orchestration_runs(board_id, id),
    FOREIGN KEY (board_id, blocking_run_id) REFERENCES orchestration_runs(board_id, id),
    CHECK (state <> 'confirmed' OR current_operation_id IS NOT NULL),
    CHECK (state <> 'empty' OR current_operation_id IS NULL)
);

CREATE INDEX orchestration_environments_to_observe ON orchestration_environments (observation_at, board_id)
    WHERE active_run_id IS NULL AND observation_at IS NOT NULL;

CREATE VIEW orchestration_queue AS
    SELECT intents.*, COALESCE(l.release_key, '') AS release_key, target.environment,
           row_number() OVER (
               PARTITION BY intents.board_id, target.environment
               ORDER BY intents.ready_at, intents.first_changed_at, intents.list_id
           ) AS queue_position
      FROM rebuild_intents intents
      JOIN board_lists l ON l.id = intents.list_id AND l.board_id = intents.board_id
      CROSS JOIN LATERAL (SELECT CASE l.kind WHEN 'release' THEN 'REG'
                                 WHEN 'qas' THEN 'QAS' WHEN 'dev' THEN 'DEV' END AS environment) target
     WHERE l.archived_at IS NULL AND target.environment IS NOT NULL;

CREATE VIEW orchestration_targets AS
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
          CROSS JOIN (VALUES ('DEV','QAS'), ('QAS','REG'), ('REG',NULL)) AS env(environment,upstream)
          CROSS JOIN LATERAL (SELECT CASE env.environment WHEN 'DEV' THEN b.dev_environment
                                  WHEN 'QAS' THEN b.qas_environment ELSE b.reg_environment END AS target_environment) mapping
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
                  AND (reg.active_run_id IS NOT NULL OR reg.has_queue OR reg.blocking_run_id IS NOT NULL)
                  THEN '等待 QAS'
             ELSE ''
           END AS upstream_wait
      FROM targets own
      LEFT JOIN targets up ON up.board_id = own.board_id AND up.environment = own.upstream
      LEFT JOIN targets reg ON reg.board_id = own.board_id AND reg.environment = 'REG';

CREATE VIEW orchestration_card_runs AS
    SELECT r.board_id, m.card_id, r.id AS run_id, r.list_id, r.environment,
           r.status AS run_status, r.created_at, r.candidate_sha,
           m.ordinal, m.status, m.input_sha, m.result_sha, m.conflict_files
      FROM orchestration_merge_steps m
      JOIN orchestration_runs r ON r.id = m.run_id
     WHERE m.card_id IS NOT NULL;

CREATE VIEW orchestration_versions AS
    SELECT request.operation_id, request.board_id, request.environment, request.target_environment, d.deployment_id,
           d.evidence || jsonb_build_object(
               'runId', r.id, 'listId', r.list_id, 'releaseKey', r.release_key
           ) AS version
      FROM orchestration_dispatches request
      JOIN orchestration_deployments d USING (operation_id)
      JOIN orchestration_runs r ON r.id = request.run_id
     WHERE d.status = 'succeeded';
