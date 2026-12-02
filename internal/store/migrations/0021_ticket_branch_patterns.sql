ALTER TABLE boards ADD COLUMN additional_ticket_branch_patterns text[] NOT NULL DEFAULT '{}';

DROP TRIGGER advance_deployment_line_branch_revision ON boards;

CREATE TRIGGER advance_deployment_line_branch_revision BEFORE UPDATE ON boards
    FOR EACH ROW WHEN ((NEW.base_branch, NEW.ticket_branch_pattern, NEW.additional_ticket_branch_patterns)
        IS DISTINCT FROM (OLD.base_branch, OLD.ticket_branch_pattern, OLD.additional_ticket_branch_patterns)
        AND (NEW.dev_environment, NEW.sit_environment, NEW.uat_environment, NEW.production_environment)
            IS NOT DISTINCT FROM (OLD.dev_environment, OLD.sit_environment, OLD.uat_environment, OLD.production_environment))
    EXECUTE FUNCTION advance_deployment_line_branch_revision();

CREATE OR REPLACE FUNCTION schedule_gitlab_branch_scan() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO gitlab_sync_state (board_id, next_scan_at)
        SELECT NEW.id, clock_timestamp() FROM repositories r
        JOIN provider_instances i ON i.id = r.instance_id
        WHERE r.id = NEW.repository_id AND i.provider = 'gitlab';
    ELSIF (NEW.base_branch, NEW.ticket_branch_pattern, NEW.additional_ticket_branch_patterns, NEW.ticket_key_pattern)
        IS DISTINCT FROM (OLD.base_branch, OLD.ticket_branch_pattern, OLD.additional_ticket_branch_patterns, OLD.ticket_key_pattern) THEN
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

DROP TRIGGER schedule_gitlab_branch_scan ON boards;

CREATE TRIGGER schedule_gitlab_branch_scan
    AFTER INSERT OR UPDATE OF base_branch, ticket_branch_pattern, additional_ticket_branch_patterns, ticket_key_pattern, scan_interval_seconds ON boards
    FOR EACH ROW EXECUTE FUNCTION schedule_gitlab_branch_scan();
