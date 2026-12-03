CREATE VIEW deployment_webhook_targets AS
    SELECT b.id AS board_id, t.target_id, t.target_environment
    FROM boards b JOIN orchestration_line_target_names t
      ON (t.board_id, t.config_revision) = (b.id, b.lines_config_revision)
    UNION ALL
    SELECT b.id, '@legacy-prod', b.production_environment
    FROM boards b
    WHERE b.production_environment <> '' AND NOT EXISTS (
        SELECT 1 FROM orchestration_line_target_names t
        WHERE (t.board_id, t.config_revision, t.target_environment) =
              (b.id, b.lines_config_revision, b.production_environment)
    );

CREATE TABLE deployment_webhook_endpoints (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id uuid NOT NULL REFERENCES boards (id),
    target_id text NOT NULL CHECK (target_id <> ''),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    deleted_at timestamptz
);

CREATE INDEX deployment_webhook_endpoints_target
    ON deployment_webhook_endpoints (board_id, target_id, id);

CREATE TABLE deployment_webhook_endpoint_versions (
    endpoint_id uuid NOT NULL REFERENCES deployment_webhook_endpoints (id),
    revision bigint NOT NULL CHECK (revision > 0),
    routing_revision bigint NOT NULL CHECK (routing_revision BETWEEN 1 AND revision),
    name text NOT NULL CHECK (name <> ''),
    url text NOT NULL,
    events text[] NOT NULL CHECK (
        cardinality(events) BETWEEN 1 AND 3 AND
        events <@ ARRAY['merge_failed', 'deploy_failed', 'deploy_succeeded']
    ),
    enabled boolean NOT NULL,
    signing_key_ref text NOT NULL CHECK (NOT enabled OR signing_key_ref <> ''),
    PRIMARY KEY (endpoint_id, revision)
);

ALTER TABLE deployment_webhook_endpoints ADD FOREIGN KEY (id, revision)
    REFERENCES deployment_webhook_endpoint_versions (endpoint_id, revision) DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE deployment_webhook_events (
    id uuid PRIMARY KEY,
    board_id uuid NOT NULL,
    target_id text NOT NULL CHECK (target_id <> ''),
    target_environment text NOT NULL CHECK (target_environment <> ''),
    run_id uuid NOT NULL,
    operation_id text,
    type text NOT NULL CHECK (
        (type = 'merge_failed' AND operation_id IS NULL) OR
        (type IN ('deploy_failed', 'deploy_succeeded') AND operation_id IS NOT NULL)
    ),
    occurred_at timestamptz NOT NULL,
    payload json NOT NULL,
    FOREIGN KEY (board_id, run_id) REFERENCES orchestration_runs (board_id, id),
    FOREIGN KEY (board_id, operation_id) REFERENCES orchestration_dispatches (board_id, operation_id)
);

CREATE UNIQUE INDEX deployment_webhook_events_run
    ON deployment_webhook_events (board_id, target_id, run_id, type) WHERE operation_id IS NULL;
CREATE UNIQUE INDEX deployment_webhook_events_operation
    ON deployment_webhook_events (board_id, target_id, operation_id, type) WHERE operation_id IS NOT NULL;

CREATE TABLE deployment_webhook_deliveries (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id uuid NOT NULL REFERENCES deployment_webhook_events (id),
    endpoint_id uuid NOT NULL,
    endpoint_revision bigint NOT NULL,
    state text NOT NULL DEFAULT 'pending' CHECK (
        state IN ('pending', 'sending', 'retrying', 'delivered', 'failed', 'cancelled')
    ),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    cycle_attempts integer NOT NULL DEFAULT 0 CHECK (cycle_attempts BETWEEN 0 AND 6 AND cycle_attempts <= attempt_count),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_attempt_at timestamptz,
    next_attempt_at timestamptz DEFAULT clock_timestamp(),
    lease_until timestamptz,
    last_http_status integer CHECK (last_http_status BETWEEN 100 AND 599),
    last_error_code text,
    UNIQUE (event_id, endpoint_id),
    FOREIGN KEY (endpoint_id, endpoint_revision) REFERENCES deployment_webhook_endpoint_versions (endpoint_id, revision),
    CHECK ((state IN ('pending', 'retrying')) = (next_attempt_at IS NOT NULL)),
    CHECK ((state = 'sending') = (lease_until IS NOT NULL))
);

CREATE INDEX deployment_webhook_deliveries_history
    ON deployment_webhook_deliveries (endpoint_id, created_at DESC, id DESC);
CREATE INDEX deployment_webhook_deliveries_due
    ON deployment_webhook_deliveries ((COALESCE(next_attempt_at, lease_until)), id)
    WHERE state IN ('pending', 'retrying', 'sending');
CREATE UNIQUE INDEX deployment_webhook_deliveries_sending
    ON deployment_webhook_deliveries (endpoint_id) WHERE state = 'sending';

-- API replicas share the key for scoped, opaque history cursors.
CREATE TABLE deployment_webhook_cursor_key (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    secret bytea NOT NULL CHECK (octet_length(secret) = 32)
);
INSERT INTO deployment_webhook_cursor_key (secret)
VALUES (uuid_send(gen_random_uuid()) || uuid_send(gen_random_uuid()));

CREATE TABLE deployment_webhook_attempts (
    delivery_id uuid NOT NULL REFERENCES deployment_webhook_deliveries (id),
    attempt_number integer NOT NULL CHECK (attempt_number > 0),
    started_at timestamptz NOT NULL,
    finished_at timestamptz,
    http_status integer CHECK (http_status BETWEEN 100 AND 599),
    error_code text,
    PRIMARY KEY (delivery_id, attempt_number)
);
