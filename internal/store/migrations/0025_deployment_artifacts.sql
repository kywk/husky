ALTER TABLE orchestration_dispatches ADD UNIQUE (board_id, run_id, operation_id);

CREATE TABLE deployment_artifact_staging (
    object_key uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    lease_until timestamptz NOT NULL
);
CREATE INDEX deployment_artifact_staging_due ON deployment_artifact_staging (lease_until, object_key);

CREATE TABLE deployment_artifacts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id uuid NOT NULL,
    run_id uuid NOT NULL,
    candidate_id uuid NOT NULL,
    target_id text NOT NULL CHECK (target_id <> ''),
    operation_id text NOT NULL,
    pipeline_id text NOT NULL CHECK (pipeline_id ~ '^[1-9][0-9]*$'),
    job_id text NOT NULL CHECK (job_id ~ '^[1-9][0-9]*$'),
    candidate_sha text NOT NULL CHECK (candidate_sha <> ''),
    path text NOT NULL CHECK (path <> ''),
    size_bytes bigint NOT NULL CHECK (size_bytes >= 0),
    sha256 text NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    received_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at > received_at),
    state text NOT NULL CHECK (state IN ('available', 'expired')),
    object_key uuid UNIQUE,
    CHECK ((state = 'available') = (object_key IS NOT NULL)),
    FOREIGN KEY (board_id, run_id, operation_id) REFERENCES orchestration_dispatches (board_id, run_id, operation_id),
    FOREIGN KEY (board_id, candidate_id) REFERENCES orchestration_runs (board_id, id),
    UNIQUE (operation_id, job_id, path),
    UNIQUE (operation_id, job_id, id)
);
CREATE INDEX deployment_artifacts_run ON deployment_artifacts (board_id, run_id, received_at DESC, id DESC);
CREATE INDEX deployment_artifacts_target ON deployment_artifacts (board_id, run_id, target_id, received_at DESC, id DESC);
CREATE INDEX deployment_artifacts_due ON deployment_artifacts (expires_at, id) WHERE state = 'available';

-- A repeated path can also be retried with a new upload ID. Reserve that ID
-- permanently for the original receipt so it cannot later claim another path.
CREATE TABLE deployment_artifact_upload_ids (
    operation_id text NOT NULL,
    job_id text NOT NULL,
    upload_id uuid NOT NULL,
    artifact_id uuid NOT NULL,
    PRIMARY KEY (operation_id, job_id, upload_id),
    FOREIGN KEY (operation_id, job_id, artifact_id) REFERENCES deployment_artifacts (operation_id, job_id, id)
);
