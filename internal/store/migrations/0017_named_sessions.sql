CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    display_name text NOT NULL,
    email text NOT NULL,
    disabled_at timestamptz
);

CREATE TABLE user_identities (
    issuer text COLLATE "C" NOT NULL CHECK (btrim(issuer) <> ''),
    subject text COLLATE "C" NOT NULL CHECK (btrim(subject) <> ''),
    user_id uuid NOT NULL REFERENCES users (id),
    PRIMARY KEY (issuer, subject)
);

CREATE TABLE user_sessions (
    token_digest bytea PRIMARY KEY CHECK (octet_length(token_digest) = 32),
    user_id uuid NOT NULL REFERENCES users (id),
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at),
    revoked_at timestamptz
);

CREATE INDEX user_sessions_unrevoked_user_idx ON user_sessions (user_id) WHERE revoked_at IS NULL;
