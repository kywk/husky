CREATE TABLE plugin_jobs (
 id text PRIMARY KEY, workspace_id uuid NOT NULL, board_scope text NOT NULL,
 family text NOT NULL, state text NOT NULL, manifest jsonb NOT NULL, evidence jsonb NOT NULL,
 runner text, generation bigint NOT NULL DEFAULT 0, expires_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 report_digest bytea, reserved_bytes bigint NOT NULL DEFAULT 0
);
CREATE INDEX plugin_jobs_fifo ON plugin_jobs(state,created_at);
CREATE TABLE plugin_outputs (
 id text PRIMARY KEY, workspace_id uuid NOT NULL, run_id text NOT NULL REFERENCES plugin_jobs(id),
 step_id text NOT NULL, name text NOT NULL, digest text NOT NULL, content bytea,
 locked boolean NOT NULL DEFAULT false, revision bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE plugin_jobs ADD COLUMN inputs jsonb NOT NULL DEFAULT '{}';
CREATE INDEX plugin_output_run ON plugin_outputs(workspace_id,run_id);
CREATE INDEX plugin_run_history ON plugin_documents(workspace_id,board_scope,(data->>'createdAt') DESC) WHERE kind='run';
