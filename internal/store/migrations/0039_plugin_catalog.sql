-- Append-only scoped revisions. No cascading links back to the deployment system.
CREATE TABLE plugin_documents (
 workspace_id uuid NOT NULL,
 board_scope text NOT NULL,
 kind text NOT NULL,
 id text NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 data jsonb NOT NULL CHECK(jsonb_typeof(data)='object'),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,board_scope,kind,id,revision)
);
CREATE INDEX plugin_history ON plugin_documents(workspace_id,board_scope,kind,id,recorded_at DESC);
CREATE VIEW plugin_current AS SELECT DISTINCT ON(workspace_id,board_scope,kind,id) *
 FROM plugin_documents ORDER BY workspace_id,board_scope,kind,id,revision DESC;
CREATE UNIQUE INDEX plugin_versions ON plugin_documents(workspace_id,(data->>'name'),(data->>'version'))
 WHERE kind='version' AND revision=1;
CREATE TABLE plugin_image_data(
 workspace_id uuid NOT NULL, id text NOT NULL, content bytea NOT NULL,
 PRIMARY KEY(workspace_id,id)
);
