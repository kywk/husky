ALTER TABLE boards ADD COLUMN production_environment text NOT NULL DEFAULT '';

CREATE TABLE release_approvals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id uuid NOT NULL REFERENCES boards (id),
    list_id uuid NOT NULL REFERENCES board_lists (id),
    release_key text NOT NULL,
    run_id text NOT NULL,
    candidate_sha text NOT NULL,
    artifact_id text NOT NULL,
    actor_id text NOT NULL,
    approved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    reg_deployment jsonb NOT NULL,
    UNIQUE (list_id, run_id, artifact_id, actor_id)
);

CREATE TABLE release_publish_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id uuid NOT NULL REFERENCES boards (id),
    list_id uuid NOT NULL REFERENCES board_lists (id),
    approval_id uuid NOT NULL REFERENCES release_approvals (id),
    run_id text NOT NULL,
    artifact_id text NOT NULL,
    requested_by text NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    candidate jsonb NOT NULL,
    deployments jsonb NOT NULL DEFAULT '[]',
    phase text NOT NULL DEFAULT 'queued' CHECK (phase IN (
        'queued', 'applying_main', 'main_applied', 'deploying', 'archiving', 'complete', 'revalidation_required'
    )),
    main_sha text NOT NULL DEFAULT '',
    code text NOT NULL DEFAULT '',
    reason text NOT NULL DEFAULT '',
    next_attempt_at timestamptz DEFAULT clock_timestamp(),
    lease_until timestamptz,
    generation bigint NOT NULL DEFAULT 0,
    CHECK ((main_sha <> '') = (phase IN ('main_applied', 'deploying', 'archiving', 'complete'))),
    CHECK (jsonb_typeof(deployments) = 'array'),
    CHECK (phase NOT IN ('deploying', 'archiving') OR jsonb_array_length(deployments) > 0),
    UNIQUE (list_id, run_id, artifact_id)
);

CREATE UNIQUE INDEX release_publish_one_open_board ON release_publish_jobs (board_id)
    WHERE phase NOT IN ('complete', 'revalidation_required');

CREATE INDEX release_publish_ready ON release_publish_jobs (next_attempt_at, id)
    WHERE next_attempt_at IS NOT NULL;

CREATE TABLE release_archives (
    id uuid PRIMARY KEY REFERENCES release_publish_jobs (id),
    board_id uuid NOT NULL REFERENCES boards (id),
    list_id uuid NOT NULL UNIQUE REFERENCES board_lists (id),
    published_at timestamptz NOT NULL,
    snapshot jsonb NOT NULL
);

CREATE INDEX release_archives_board ON release_archives (board_id, published_at DESC, id);
