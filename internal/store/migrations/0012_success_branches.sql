ALTER TABLE orchestration_runs ADD COLUMN success_ref text;

-- Both schedulers and candidate fan-out use the target in the run's pinned
-- configuration. The legacy scheduler identifies it by the default stage.
CREATE FUNCTION orchestration_success_target(p_board uuid, p_revision bigint, p_target text, p_environment text)
RETURNS TABLE (target_id text, success_branch text) LANGUAGE sql STABLE AS $$
    SELECT target->>'id', target->>'successBranch'
    FROM deployment_line_configs c
    CROSS JOIN LATERAL jsonb_array_elements(c.topology->'targets') target
    WHERE (c.board_id, c.revision) = (p_board, p_revision)
      AND target->>'id' = COALESCE(p_target, (
          SELECT stage->>'targetId'
          FROM jsonb_array_elements(c.topology->'lines') line
          CROSS JOIN LATERAL jsonb_array_elements(line->'stages') stage
          WHERE line->>'id' = 'default' AND stage->>'id' = lower(p_environment)
      ));
$$;

CREATE FUNCTION orchestration_default_success_ref(run orchestration_runs)
RETURNS text LANGUAGE sql IMMUTABLE AS $$
    SELECT 'refs/heads/husky/' || CASE
        WHEN run.line_id IS NULL AND run.environment = 'SIT' AND starts_with(run.preview_ref, 'refs/heads/preview/qas/')
            THEN 'qas'
        WHEN run.line_id IS NULL AND run.environment = 'UAT'
            THEN 'release/' || run.release_key
        WHEN run.line_id IS NULL
            THEN lower(run.environment)
        WHEN run.line_id = 'default' AND run.stage_id = 'uat' AND run.candidate_run_id IS NULL AND run.release_key <> ''
            THEN 'release/' || run.release_key
        WHEN run.line_id = 'default' AND run.stage_id IN ('dev', 'sit') AND run.candidate_run_id IS NULL
            THEN run.stage_id
        ELSE 'targets/' || run.target_id
    END;
$$;

-- Old runs keep their existing destinations, including migrated QAS runs that
-- already have a compare-and-swap expectation. Never repin them from settings.
UPDATE orchestration_runs r SET success_ref = orchestration_default_success_ref(r);

ALTER TABLE orchestration_runs ALTER COLUMN success_ref SET NOT NULL,
    ADD CHECK (starts_with(success_ref, 'refs/heads/') AND length(success_ref) > length('refs/heads/'));

CREATE FUNCTION pin_orchestration_success_ref() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    branch text;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.success_ref IS DISTINCT FROM OLD.success_ref THEN
            RAISE EXCEPTION 'an orchestration run cannot change its success ref';
        END IF;
        RETURN NEW;
    END IF;

    SELECT success_branch INTO branch
    FROM orchestration_success_target(NEW.board_id, NEW.config_revision, NEW.target_id, NEW.environment);
    IF NEW.target_id IS NOT NULL AND NOT FOUND THEN
        RAISE EXCEPTION 'unknown target % in orchestration configuration %', NEW.target_id, NEW.config_revision;
    END IF;
    NEW.success_ref := COALESCE('refs/heads/' || NULLIF(branch, ''), orchestration_default_success_ref(NEW));
    RETURN NEW;
END;
$$;

-- PostgreSQL fires same-kind triggers in name order. DL1 first pins config_revision.
CREATE TRIGGER pin_orchestration_success_ref BEFORE INSERT OR UPDATE OF success_ref ON orchestration_runs
    FOR EACH ROW EXECUTE FUNCTION pin_orchestration_success_ref();

CREATE INDEX orchestration_runs_custom_success_ref ON orchestration_runs (board_id, success_ref)
    WHERE NOT starts_with(success_ref, 'refs/heads/husky/');

-- Remember emitted refs after a settings change so delayed webhooks and scans
-- cannot treat an earlier success branch as a source ticket.
CREATE VIEW deployment_success_refs AS
    SELECT b.id AS board_id, 'refs/heads/' || (target->>'successBranch') AS ref
    FROM boards b JOIN deployment_line_configs c ON (c.board_id, c.revision) = (b.id, b.lines_config_revision)
    CROSS JOIN LATERAL jsonb_array_elements(c.topology->'targets') target
    WHERE target->>'successBranch' <> ''
    UNION
    SELECT board_id, success_ref FROM orchestration_runs
    WHERE NOT starts_with(success_ref, 'refs/heads/husky/');
