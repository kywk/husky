ALTER TABLE workspaces ADD COLUMN ticket_url_template text NOT NULL DEFAULT ''
    CHECK (char_length(ticket_url_template) <= 512 AND
           (ticket_url_template = '' OR (ticket_url_template ~ '^https?://' AND
            strpos(ticket_url_template, '{ticketKey}') > 0)));

CREATE TABLE workspace_ticket_metadata (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    ticket_key text NOT NULL CHECK (ticket_key <> ''),
    title text NOT NULL DEFAULT '' CHECK (char_length(title) <= 200),
    notes text NOT NULL DEFAULT '' CHECK (char_length(notes) <= 4000),
    external_source text,
    external_synced_at timestamptz,
    updated_by text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (workspace_id, ticket_key)
);
