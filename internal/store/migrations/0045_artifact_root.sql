-- HA05: every replica that serves the shared artifact root records a probe
-- nonce; the others must see the same bytes before they report ready.
CREATE TABLE artifact_root_probes (
    replica text PRIMARY KEY CHECK (replica ~ '^[A-Za-z0-9_.-]{1,64}$'),
    root_id text NOT NULL,
    nonce text NOT NULL,
    written_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
-- Objects that vanished while the root looked healthy are kept for review
-- instead of being treated as already deleted.
CREATE TABLE deployment_artifact_anomalies (
    id bigserial PRIMARY KEY,
    artifact_id uuid,
    object_key uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('missing_on_cleanup', 'missing_on_download')),
    replica text NOT NULL,
    detected_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    resolved_at timestamptz
);
CREATE UNIQUE INDEX deployment_artifact_anomalies_open ON deployment_artifact_anomalies (object_key, kind) WHERE resolved_at IS NULL;
