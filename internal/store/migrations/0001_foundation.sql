CREATE TABLE workspaces (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (btrim(name) <> ''),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE workspace_memberships (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    subject_id text NOT NULL CHECK (btrim(subject_id) <> ''),
    PRIMARY KEY (workspace_id, subject_id)
);

CREATE TABLE provider_instances (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider text NOT NULL,
    base_url text NOT NULL,
    UNIQUE (provider, base_url)
);

CREATE TABLE connections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    instance_id uuid NOT NULL REFERENCES provider_instances (id),
    credential_ref text NOT NULL CHECK (credential_ref ~ '^env:[A-Za-z_][A-Za-z0-9_]*$'),
    webhook_secret_ref text NOT NULL DEFAULT ''
        CHECK (webhook_secret_ref = '' OR webhook_secret_ref ~ '^env:[A-Za-z_][A-Za-z0-9_]*$'),
    UNIQUE (workspace_id, instance_id, id)
);

CREATE TABLE repositories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL,
    instance_id uuid NOT NULL,
    connection_id uuid NOT NULL,
    project_id text NOT NULL CHECK (project_id ~ '^[1-9][0-9]*$'),
    project_path text NOT NULL DEFAULT '',
    FOREIGN KEY (workspace_id, instance_id, connection_id)
        REFERENCES connections (workspace_id, instance_id, id),
    UNIQUE (workspace_id, id),
    CONSTRAINT repositories_platform_project_unique UNIQUE (instance_id, project_id)
);

CREATE INDEX repositories_connection_idx ON repositories (connection_id, project_id);

CREATE TABLE boards (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL,
    repository_id uuid NOT NULL UNIQUE,
    name text NOT NULL CHECK (btrim(name) <> ''),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    base_branch text NOT NULL DEFAULT 'main',
    ticket_branch_pattern text NOT NULL DEFAULT 'ticket/*',
    ticket_key_pattern text NOT NULL DEFAULT '([A-Z][A-Z0-9]*-[0-9]+)',
    scan_interval_seconds integer NOT NULL DEFAULT 300 CHECK (scan_interval_seconds > 0),
    debounce_seconds integer NOT NULL DEFAULT 10 CHECK (debounce_seconds > 0),
    debounce_max_seconds integer NOT NULL DEFAULT 60 CHECK (debounce_max_seconds > 0),
    dev_environment text NOT NULL DEFAULT 'DEV' CHECK (btrim(dev_environment) <> ''),
    qas_environment text NOT NULL DEFAULT 'QAS' CHECK (btrim(qas_environment) <> ''),
    reg_environment text NOT NULL DEFAULT 'REG' CHECK (btrim(reg_environment) <> ''),
    FOREIGN KEY (workspace_id, repository_id) REFERENCES repositories (workspace_id, id)
);

CREATE INDEX boards_workspace_idx ON boards (workspace_id, name, id);

CREATE TABLE board_lists (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id uuid NOT NULL REFERENCES boards (id),
    kind text NOT NULL CHECK (kind IN ('local', 'dev', 'qas', 'release')),
    position bigint NOT NULL,
    release_key text,
    archived_at timestamptz CHECK (archived_at IS NULL OR kind = 'release'),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    UNIQUE (board_id, id),
    UNIQUE (board_id, position),
    UNIQUE (board_id, release_key),
    CHECK (CASE kind
        WHEN 'local' THEN position = 0 AND release_key IS NULL
        WHEN 'dev' THEN position = 1 AND release_key IS NULL
        WHEN 'qas' THEN position = 2 AND release_key IS NULL
        WHEN 'release' THEN position >= 3 AND release_key IS NOT NULL AND btrim(release_key) <> ''
    END)
);

CREATE TABLE cards (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id uuid NOT NULL,
    list_id uuid NOT NULL,
    branch_ref text NOT NULL CHECK (branch_ref LIKE 'refs/heads/_%'),
    ticket_key text NOT NULL DEFAULT '',
    sha text NOT NULL CHECK (sha <> ''),
    branch_present boolean NOT NULL DEFAULT true,
    position bigint NOT NULL CHECK (position >= 0),
    archived_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (board_id, list_id) REFERENCES board_lists (board_id, id)
);

CREATE UNIQUE INDEX cards_active_branch_idx ON cards (board_id, branch_ref) WHERE archived_at IS NULL;
CREATE INDEX cards_active_list_idx ON cards (list_id, position, id) WHERE archived_at IS NULL;

CREATE TABLE rebuild_intents (
    list_id uuid PRIMARY KEY,
    board_id uuid NOT NULL,
    target_revision bigint NOT NULL CHECK (target_revision > 0),
    first_changed_at timestamptz NOT NULL,
    last_changed_at timestamptz NOT NULL,
    ready_at timestamptz NOT NULL,
    FOREIGN KEY (board_id, list_id) REFERENCES board_lists (board_id, id),
    CHECK (first_changed_at <= last_changed_at)
);

CREATE INDEX rebuild_intents_ready_idx ON rebuild_intents (ready_at, list_id);
