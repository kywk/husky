CREATE TABLE plugin_events (
 workspace_id uuid NOT NULL, board_scope text NOT NULL, event_key text NOT NULL,
 occurred_at timestamptz NOT NULL, outcome text NOT NULL, run_id text REFERENCES plugin_jobs(id),
 PRIMARY KEY(workspace_id,board_scope,event_key)
);
CREATE TABLE plugin_receipts (
 id text PRIMARY KEY, run_id text NOT NULL REFERENCES plugin_jobs(id),
 status text NOT NULL DEFAULT 'pending', created_at timestamptz NOT NULL DEFAULT now()
);
