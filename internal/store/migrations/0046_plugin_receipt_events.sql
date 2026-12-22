-- HA08: append-only history of every delivery claim and outcome, so a family's
-- deliveries can be reconstructed across attempts and retries.
CREATE TABLE plugin_receipt_events (
    id bigserial PRIMARY KEY,
    receipt_id text NOT NULL REFERENCES plugin_receipts(id),
    run_id text NOT NULL REFERENCES plugin_jobs(id),
    status text NOT NULL CHECK (status IN ('pending', 'succeeded', 'failed', 'unknown', 'reused')),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX plugin_receipt_events_receipt ON plugin_receipt_events (receipt_id, id);
