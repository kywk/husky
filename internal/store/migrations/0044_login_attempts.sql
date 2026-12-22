-- HA04: login limits shared by every API replica. Keys are SHA-256 digests of
-- the normalized account or client address, never the plain values.
CREATE TABLE login_attempts (
    key bytea NOT NULL CHECK (octet_length(key) = 32),
    attempted_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX login_attempts_key_time ON login_attempts (key, attempted_at);
CREATE INDEX login_attempts_time ON login_attempts (attempted_at);
