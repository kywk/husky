CREATE TABLE gitlab_event_inbox (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repository_id uuid NOT NULL REFERENCES repositories (id),
    event_id text NOT NULL CHECK (event_id <> ''),
    kind text NOT NULL CHECK (kind IN ('branch_push', 'ci')),
    branch_ref text NOT NULL DEFAULT '',
    pipeline_id text NOT NULL DEFAULT '',
    received_at timestamptz NOT NULL DEFAULT now(),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    processed_at timestamptz,
    attempts integer NOT NULL DEFAULT 0,
    last_error text NOT NULL DEFAULT '',
    UNIQUE (repository_id, event_id),
    CHECK (CASE kind
        WHEN 'branch_push' THEN branch_ref LIKE 'refs/heads/_%' AND pipeline_id = ''
        WHEN 'ci' THEN branch_ref = '' AND pipeline_id ~ '^[1-9][0-9]*$'
    END)
);

CREATE INDEX gitlab_event_inbox_due_idx ON gitlab_event_inbox (repository_id, next_attempt_at, id)
    WHERE processed_at IS NULL;

CREATE TABLE gitlab_sync_state (
    board_id uuid PRIMARY KEY REFERENCES boards (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    last_scan_at timestamptz,
    last_successful_scan_at timestamptz,
    scan_retry_at timestamptz,
    scan_error text NOT NULL DEFAULT '',
    lease_until timestamptz,
    generation bigint NOT NULL DEFAULT 0
);
