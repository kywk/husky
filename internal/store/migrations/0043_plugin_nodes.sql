CREATE TABLE plugin_nodes(
 id text PRIMARY KEY, name text NOT NULL, platform text NOT NULL, pool text NOT NULL,
 capacity integer NOT NULL CHECK(capacity BETWEEN 1 AND 32),
 revision bigint NOT NULL DEFAULT 1, draining boolean NOT NULL DEFAULT false, heartbeat timestamptz
);
