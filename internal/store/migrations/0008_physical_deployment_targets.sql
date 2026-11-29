ALTER TABLE orchestration_runs ADD COLUMN target_environment text NOT NULL DEFAULT '';

ALTER TABLE orchestration_dispatches
    ADD COLUMN explicit_target boolean NOT NULL DEFAULT false,
    ADD COLUMN publication boolean NOT NULL DEFAULT false;

UPDATE orchestration_dispatches SET publication = true WHERE environment = 'PROD';

UPDATE orchestration_runs r SET target_environment = COALESCE(
    (SELECT d.target_environment FROM orchestration_dispatches d
      WHERE d.run_id = r.id AND NOT d.publication ORDER BY d.operation_id LIMIT 1),
    (SELECT NULLIF(e.observed_target, '') FROM orchestration_environments e
      WHERE e.board_id = r.board_id AND e.environment = r.environment AND e.active_run_id = r.id),
    CASE r.environment WHEN 'DEV' THEN b.dev_environment WHEN 'SIT' THEN b.sit_environment ELSE b.uat_environment END
)
FROM boards b WHERE b.id = r.board_id;

CREATE TABLE orchestration_target_reservations (
    board_id uuid NOT NULL REFERENCES boards(id),
    target_environment text NOT NULL CHECK (target_environment <> ''),
    run_id uuid,
    operation_id text,
    PRIMARY KEY (board_id, target_environment),
    UNIQUE (run_id),
    UNIQUE (operation_id),
    FOREIGN KEY (board_id, run_id) REFERENCES orchestration_runs(board_id, id),
    FOREIGN KEY (board_id, operation_id) REFERENCES orchestration_dispatches(board_id, operation_id),
    CHECK ((run_id IS NOT NULL) <> (operation_id IS NOT NULL))
);

-- Keep in-flight work ahead of work that has not made an external call yet.
INSERT INTO orchestration_target_reservations(board_id, target_environment, run_id, operation_id)
SELECT board_id, target_environment, run_id, operation_id FROM (
    SELECT r.board_id, r.target_environment, r.id AS run_id, NULL::text AS operation_id,
           (d.dispatch_started_at IS NOT NULL) AS dispatched, r.created_at
      FROM orchestration_runs r JOIN orchestration_environments e ON e.active_run_id = r.id
      LEFT JOIN orchestration_dispatches d ON d.run_id = r.id AND NOT d.publication
    UNION ALL
    SELECT d.board_id, d.target_environment, NULL::uuid, d.operation_id,
           (d.dispatch_started_at IS NOT NULL), j.requested_at
      FROM release_publish_jobs j
      JOIN orchestration_dispatches d ON d.board_id = j.board_id AND d.run_id::text = j.run_id AND d.publication
     WHERE j.phase = 'deploying' AND d.closed_at IS NULL
) pending
WHERE target_environment <> ''
ORDER BY dispatched DESC, created_at, COALESCE(run_id::text, operation_id)
ON CONFLICT DO NOTHING;

-- Published production evidence was previously stored only on the release job.
INSERT INTO orchestration_deployments(operation_id, status, started_at, finished_at, pipeline_id, pipeline_url, deployment_id, evidence)
SELECT d.operation_id, 'succeeded', COALESCE(NULLIF(a.value->>'startedAt', '')::timestamptz, j.requested_at),
       (a.value->'evidence'->>'deployedAt')::timestamptz, a.value->'evidence'->'pipeline'->>'id',
       COALESCE(a.value->'evidence'->'pipeline'->>'url', ''), a.value->'evidence'->>'deploymentId', a.value->'evidence'
  FROM release_publish_jobs j CROSS JOIN LATERAL jsonb_array_elements(j.deployments) a
  JOIN orchestration_dispatches d ON d.operation_id = a.value->>'operationId' AND d.board_id = j.board_id AND d.publication
 WHERE a.value->>'status' = 'succeeded' AND jsonb_typeof(a.value->'evidence') = 'object'
ON CONFLICT DO NOTHING;

CREATE VIEW orchestration_physical_versions AS
    SELECT DISTINCT ON (v.board_id, v.target_environment) v.*
      FROM orchestration_versions v JOIN orchestration_deployments d USING (operation_id)
     ORDER BY v.board_id, v.target_environment, (v.version->>'deployedAt')::timestamptz DESC NULLS LAST,
              d.finished_at DESC NULLS LAST, v.operation_id DESC;
