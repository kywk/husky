ALTER TABLE connections
    ADD COLUMN workspace_managed boolean NOT NULL DEFAULT false,
    ADD COLUMN access_token_ciphertext bytea,
    DROP CONSTRAINT connections_credential_ref_check,
    ADD CONSTRAINT connections_credential_ref_check CHECK (
        (credential_ref ~ '^env:[A-Za-z_][A-Za-z0-9_]*$' AND access_token_ciphertext IS NULL)
        OR (workspace_managed AND credential_ref = '')
    ),
    ADD CHECK (workspace_managed OR access_token_ciphertext IS NULL);

CREATE UNIQUE INDEX connections_workspace_managed_idx
    ON connections (workspace_id, instance_id) WHERE workspace_managed;

CREATE TABLE workspace_gitlab_settings (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces (id),
    instance_id uuid NOT NULL,
    connection_id uuid NOT NULL,
    group_identifier text NOT NULL,
    include_subgroups boolean NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    FOREIGN KEY (workspace_id, instance_id, connection_id)
        REFERENCES connections (workspace_id, instance_id, id)
);
