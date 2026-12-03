-- Only facts that agree with the immutable dispatch and candidate can identify a version.
CREATE VIEW control_center_verified_deployments AS
SELECT a.board_id, a.target_environment, a.operation_id, a.run_id,
       COALESCE(r.candidate_run_id, r.id) AS candidate_id, a.environment, a.publication,
       a.candidate_sha AS sha, d.evidence->>'artifactId' AS artifact_id,
       d.evidence#>>'{pipeline,id}' AS pipeline_id, d.deployment_id, proof.deployed_at, d.attempt_order,
       jsonb_build_object(
           'runId', a.run_id, 'candidateId', COALESCE(r.candidate_run_id, r.id), 'operationId', a.operation_id,
           'sha', a.candidate_sha, 'artifactId', d.evidence->>'artifactId',
           'pipeline', jsonb_build_object('id', d.evidence#>>'{pipeline,id}',
               'url', COALESCE(NULLIF(d.evidence#>>'{pipeline,url}', ''), d.pipeline_url)),
           'deploymentId', d.deployment_id, 'deployedAt', proof.deployed_at
       ) AS version
  FROM orchestration_dispatches a
  JOIN orchestration_deployments d USING (operation_id)
  JOIN orchestration_runs r ON (r.board_id, r.id) = (a.board_id, a.run_id)
  CROSS JOIN LATERAL (SELECT CASE
      WHEN pg_input_is_valid(d.evidence->>'deployedAt', 'timestamp with time zone')
      THEN (d.evidence->>'deployedAt')::timestamptz END AS deployed_at) proof
 WHERE d.status = 'succeeded' AND a.target_environment <> ''
   AND a.candidate_sha = r.candidate_sha AND (a.publication OR a.target_environment = r.target_environment)
   AND d.evidence->>'environment' = a.environment AND d.evidence->>'sha' = a.candidate_sha
   AND d.evidence->>'artifactId' <> '' AND (a.artifact_id = '' OR a.artifact_id = d.evidence->>'artifactId')
   AND d.deployment_id <> '' AND d.deployment_id = d.evidence->>'deploymentId'
   AND d.evidence#>>'{pipeline,id}' <> '' AND (d.pipeline_id = '' OR d.pipeline_id = d.evidence#>>'{pipeline,id}')
   AND isfinite(proof.deployed_at) AND proof.deployed_at > '0001-01-01 00:00:00+00'::timestamptz;

CREATE VIEW control_center_configured_targets AS
SELECT b.id AS board_id, t.target_id, t.target_environment,
       t.release_target OR t.target_environment = b.production_environment AS production
  FROM boards b JOIN orchestration_line_target_names t
    ON (t.board_id, t.config_revision) = (b.id, b.lines_config_revision)
 WHERE t.target_environment <> ''
UNION ALL
SELECT b.id, '@legacy-prod', b.production_environment, true
  FROM boards b
 WHERE b.production_environment <> ''
   AND NOT EXISTS (SELECT 1 FROM orchestration_line_target_names t
                    WHERE (t.board_id, t.config_revision, t.target_environment) =
                          (b.id, b.lines_config_revision, b.production_environment));

CREATE TABLE control_center_target_observations (
    board_id uuid NOT NULL REFERENCES boards (id),
    target_environment text NOT NULL CHECK (target_environment <> ''),
    state text NOT NULL CHECK (state IN ('empty', 'confirmed', 'unknown')),
    current_operation_id text,
    observed_at timestamptz,
    source text NOT NULL,
    next_observation_at timestamptz NOT NULL DEFAULT '-infinity',
    generation bigint NOT NULL DEFAULT 0,
    lease_until timestamptz,
    PRIMARY KEY (board_id, target_environment),
    FOREIGN KEY (board_id, current_operation_id) REFERENCES orchestration_dispatches (board_id, operation_id),
    CHECK ((state = 'confirmed') = (current_operation_id IS NOT NULL))
);

-- This is the legacy current pointer, which may already refer to a rollback.
-- Configured targets without a current pointer start unknown and are observed by the worker.
WITH legacy AS (
    SELECT e.board_id, e.observed_target,
           CASE WHEN proof.operation_id IS NOT NULL AND e.state IN ('confirmed','deploying') THEN 'confirmed'
                WHEN e.state = 'empty' THEN 'empty' ELSE 'unknown' END AS state,
           CASE WHEN e.state IN ('confirmed','deploying') THEN proof.operation_id END AS operation_id
      FROM orchestration_environments e
      JOIN boards b ON b.id = e.board_id
      LEFT JOIN control_center_verified_deployments proof
        ON (proof.board_id, proof.target_environment, proof.operation_id) =
           (e.board_id, e.observed_target, e.current_operation_id)
     WHERE e.observed_target <> ''
       AND e.observed_target = CASE e.environment WHEN 'DEV' THEN b.dev_environment
                                         WHEN 'SIT' THEN b.sit_environment ELSE b.uat_environment END
)
INSERT INTO control_center_target_observations (board_id, target_environment, state, current_operation_id, source)
SELECT board_id, observed_target,
       CASE WHEN count(DISTINCT (state, operation_id)) = 1 THEN min(state) ELSE 'unknown' END,
       CASE WHEN count(DISTINCT (state, operation_id)) = 1 THEN min(operation_id) END, 'legacy'
  FROM legacy GROUP BY board_id, observed_target;

-- Worker writes and finished attempts share this generation. A write invalidates
-- any observation whose provider call began under an earlier generation.
CREATE FUNCTION control_center_record_observation(
    p_board uuid, p_target text, p_state text, p_operation text, p_at timestamptz, p_source text,
    p_next timestamptz
) RETURNS void LANGUAGE sql AS $$
    INSERT INTO control_center_target_observations AS previous (
        board_id, target_environment, state, current_operation_id, observed_at, source, next_observation_at
    ) VALUES (p_board, p_target, p_state, p_operation, p_at, p_source, p_next)
    ON CONFLICT (board_id, target_environment) DO UPDATE
       SET state = EXCLUDED.state, current_operation_id = EXCLUDED.current_operation_id,
           observed_at = EXCLUDED.observed_at, source = EXCLUDED.source,
           next_observation_at = EXCLUDED.next_observation_at, generation = previous.generation + 1,
           lease_until = NULL
$$;

CREATE FUNCTION control_center_track_deployment() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF OLD.status = NEW.status THEN
            RETURN NULL;
        END IF;
    END IF;
    IF NEW.status = 'succeeded' THEN
        PERFORM control_center_record_observation(
            v.board_id, v.target_environment, 'confirmed', v.operation_id, clock_timestamp(), 'deployment',
            clock_timestamp() + interval '5 minutes')
        FROM control_center_verified_deployments v WHERE v.operation_id = NEW.operation_id;
    ELSIF NEW.status = 'deployment_failed' THEN
        PERFORM control_center_record_observation(
            a.board_id, a.target_environment, 'unknown', NULL, clock_timestamp(), 'deployment_failed', clock_timestamp())
        FROM orchestration_dispatches a WHERE a.operation_id = NEW.operation_id AND a.target_environment <> '';
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER control_center_deployment_changed
    AFTER INSERT OR UPDATE OF status ON orchestration_deployments
    FOR EACH ROW WHEN (NEW.status IN ('succeeded','deployment_failed'))
    EXECUTE FUNCTION control_center_track_deployment();

-- Publication successes go through orchestration_deployments. The publication
-- worker keeps failed attempts in its own job journal.
CREATE FUNCTION control_center_track_publication_failure() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    attempt jsonb := NEW.deployments -> -1;
BEGIN
    IF attempt->>'status' = 'deployment_failed'
       AND (attempt->>'operationId', attempt->>'status') IS DISTINCT FROM
           ((OLD.deployments -> -1)->>'operationId', (OLD.deployments -> -1)->>'status') THEN
        PERFORM control_center_record_observation(
            a.board_id, a.target_environment, 'unknown', NULL, clock_timestamp(), 'deployment_failed', clock_timestamp())
          FROM orchestration_dispatches a
         WHERE a.board_id = NEW.board_id AND a.operation_id = attempt->>'operationId'
           AND a.run_id::text = NEW.run_id AND a.publication AND a.target_environment <> '';
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER control_center_publication_failed
    AFTER UPDATE OF deployments ON release_publish_jobs
    FOR EACH ROW EXECUTE FUNCTION control_center_track_publication_failure();

-- Signing survives worker/API restart and lets expired IDs remain distinguishable after cleanup.
CREATE TABLE control_center_snapshot_signing (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    signing_key text NOT NULL DEFAULT (gen_random_uuid()::text || gen_random_uuid()::text)
);
INSERT INTO control_center_snapshot_signing DEFAULT VALUES;

CREATE TABLE control_center_read_snapshots (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    subject_id text NOT NULL,
    endpoint text NOT NULL CHECK (endpoint IN ('overview','tickets')),
    board_ids text[] NOT NULL,
    different_only boolean NOT NULL,
    columns jsonb NOT NULL,
    as_of timestamptz NOT NULL DEFAULT transaction_timestamp(),
    expires_at timestamptz NOT NULL DEFAULT (transaction_timestamp() + interval '15 minutes')
);
CREATE INDEX control_center_snapshot_expiry ON control_center_read_snapshots (expires_at, id);

CREATE TABLE control_center_snapshot_scopes (
    snapshot_id uuid NOT NULL REFERENCES control_center_read_snapshots (id) ON DELETE CASCADE,
    scope text COLLATE "C" NOT NULL,
    total_tickets integer CHECK (total_tickets >= 0),
    PRIMARY KEY (snapshot_id, scope)
);

CREATE TABLE control_center_snapshot_members (
    snapshot_id uuid NOT NULL,
    scope text COLLATE "C" NOT NULL,
    sort_key bigint NOT NULL CHECK (sort_key > 0),
    item jsonb NOT NULL,
    FOREIGN KEY (snapshot_id, scope) REFERENCES control_center_snapshot_scopes (snapshot_id, scope) ON DELETE CASCADE,
    PRIMARY KEY (snapshot_id, scope, sort_key)
);

CREATE VIEW control_center_deployment_attempts AS
SELECT a.board_id, a.target_environment, a.operation_id, a.run_id, a.publication, a.dispatch_started_at,
       d.status, d.reason, COALESCE(d.finished_at, d.started_at) AS activity_at, d.attempt_order
  FROM orchestration_dispatches a JOIN orchestration_deployments d USING (operation_id)
UNION ALL
SELECT a.board_id, a.target_environment, a.operation_id, a.run_id, true, a.dispatch_started_at,
       item.value->>'status', COALESCE(NULLIF(item.value->>'reason', ''),
           CASE WHEN item.ordinality = jsonb_array_length(j.deployments) THEN j.reason ELSE '' END),
       COALESCE(CASE WHEN pg_input_is_valid(stamp.value, 'timestamp with time zone')
                     THEN stamp.value::timestamptz END, a.closed_at, j.requested_at), item.ordinality
  FROM release_publish_jobs j
 CROSS JOIN LATERAL jsonb_array_elements(j.deployments) WITH ORDINALITY AS item
  JOIN orchestration_dispatches a ON a.board_id = j.board_id
   AND a.operation_id = item.value->>'operationId' AND a.publication AND a.run_id::text = j.run_id
 CROSS JOIN LATERAL (SELECT COALESCE(item.value->>'finishedAt', item.value->>'startedAt') AS value) stamp
 WHERE item.value->>'status' IN ('pending','deploying','unknown','ci_failed','deployment_failed');
