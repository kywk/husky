ALTER TABLE gitlab_sync_state
    ADD COLUMN next_scan_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN scan_rule_revision bigint NOT NULL DEFAULT 0,
    ADD COLUMN scan_cursor text NOT NULL DEFAULT '',
    ADD COLUMN scan_cursors text[] NOT NULL DEFAULT '{}',
    ADD COLUMN scan_listed boolean NOT NULL DEFAULT false;

UPDATE gitlab_sync_state s
SET next_scan_at = COALESCE(s.scan_retry_at, s.last_scan_at + make_interval(secs => b.scan_interval_seconds), s.created_at)
FROM boards b WHERE b.id = s.board_id;

ALTER TABLE gitlab_sync_state DROP COLUMN scan_retry_at;

INSERT INTO gitlab_sync_state (board_id)
SELECT b.id FROM boards b JOIN repositories r ON r.id = b.repository_id
JOIN provider_instances i ON i.id = r.instance_id WHERE i.provider = 'gitlab'
ON CONFLICT DO NOTHING;

CREATE INDEX gitlab_sync_due_idx ON gitlab_sync_state (next_scan_at, board_id);
CREATE INDEX gitlab_event_inbox_global_due_idx ON gitlab_event_inbox (kind, next_attempt_at, id) INCLUDE (repository_id)
    WHERE processed_at IS NULL;

CREATE TABLE gitlab_scan_branches (
    board_id uuid NOT NULL REFERENCES gitlab_sync_state (board_id) ON DELETE CASCADE,
    branch_ref text NOT NULL,
    listed_sha text NOT NULL,
    verify_at timestamptz NOT NULL DEFAULT '-infinity',
    PRIMARY KEY (board_id, branch_ref)
);

CREATE INDEX gitlab_scan_branches_verify_idx ON gitlab_scan_branches (board_id, verify_at, branch_ref);

CREATE FUNCTION schedule_gitlab_branch_scan() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO gitlab_sync_state (board_id, next_scan_at)
        SELECT NEW.id, clock_timestamp() FROM repositories r
        JOIN provider_instances i ON i.id = r.instance_id
        WHERE r.id = NEW.repository_id AND i.provider = 'gitlab';
    ELSIF (NEW.base_branch, NEW.ticket_branch_pattern, NEW.ticket_key_pattern)
        IS DISTINCT FROM (OLD.base_branch, OLD.ticket_branch_pattern, OLD.ticket_key_pattern) THEN
        -- Keep the board lease, but invalidate results read under the old rules.
        UPDATE gitlab_sync_state SET next_scan_at = clock_timestamp(), scan_rule_revision = scan_rule_revision + 1,
            scan_cursor = '', scan_cursors = '{}', scan_listed = false WHERE board_id = NEW.id;
        DELETE FROM gitlab_scan_branches WHERE board_id = NEW.id;
    ELSIF NEW.scan_interval_seconds <> OLD.scan_interval_seconds THEN
        UPDATE gitlab_sync_state SET next_scan_at = last_scan_at + make_interval(secs => NEW.scan_interval_seconds)
        WHERE board_id = NEW.id AND NOT scan_listed AND scan_cursor = '' AND scan_error = ''
            AND next_scan_at = last_scan_at + make_interval(secs => OLD.scan_interval_seconds);
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER schedule_gitlab_branch_scan
    AFTER INSERT OR UPDATE OF base_branch, ticket_branch_pattern, ticket_key_pattern, scan_interval_seconds ON boards
    FOR EACH ROW EXECUTE FUNCTION schedule_gitlab_branch_scan();
