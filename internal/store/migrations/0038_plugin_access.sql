CREATE TABLE plugin_grants (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    subject text NOT NULL CHECK (subject <> ''),
    board_scope text NOT NULL DEFAULT '',
    role text NOT NULL CHECK (role IN ('manager','developer','operator','reader')),
    PRIMARY KEY (workspace_id,subject,board_scope,role),
    CHECK (board_scope='' OR role IN ('operator','reader'))
);
CREATE TABLE plugin_requests (
    workspace_id uuid NOT NULL,
    actor text NOT NULL,
    resource text NOT NULL,
    request_key text NOT NULL,
    digest bytea NOT NULL,
    status integer NOT NULL,
    response jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(workspace_id,actor,resource,request_key)
);
CREATE TABLE plugin_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    workspace_id uuid NOT NULL,
    actor text NOT NULL,
    resource text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX plugin_audit_by_workspace ON plugin_audit(workspace_id,id DESC);
