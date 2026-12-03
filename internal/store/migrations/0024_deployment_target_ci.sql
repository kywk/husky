ALTER TABLE orchestration_runs ADD COLUMN target_config jsonb;
ALTER TABLE orchestration_dispatches ADD COLUMN target_config jsonb;
ALTER TABLE release_approvals ADD COLUMN target_configs jsonb;

CREATE FUNCTION orchestration_target_config(
    p_board uuid, p_revision bigint, p_target text, p_environment text, p_default_ref text, p_formal boolean
) RETURNS jsonb LANGUAGE sql STABLE AS $$
    SELECT jsonb_strip_nulls(jsonb_build_object(
        'targetId', p_target, 'environment', p_environment,
        'successRef', COALESCE('refs/heads/' || NULLIF(target.data->>'successBranch', ''), p_default_ref),
        'configurationRevision', p_revision
    )) || jsonb_build_object('ci', COALESCE(target.data->'ci', jsonb_build_object(
        'triggerMode', CASE WHEN p_formal THEN 'approval_only' ELSE 'after_merge' END,
        'deploymentJob', NULL, 'artifactPaths', '[]'::jsonb
    )))
    FROM (VALUES (1)) AS anchor(n)
    LEFT JOIN deployment_line_configs c ON (c.board_id, c.revision) = (p_board, p_revision)
    LEFT JOIN LATERAL jsonb_array_elements(c.topology->'targets') AS target(data)
      ON target.data->>'id' = p_target AND target.data->>'environment' = p_environment
$$;

-- Runs already in flight and their dispatches retain the old protocol.
-- The line-config and success-ref triggers have already pinned those fields.
CREATE FUNCTION pin_orchestration_target_config() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    target_id text;
    formal boolean;
    physical_environment text := NEW.target_environment;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.target_config IS DISTINCT FROM OLD.target_config THEN
            RAISE EXCEPTION 'an orchestration run cannot change its target configuration';
        END IF;
        RETURN NEW;
    END IF;
    IF physical_environment = '' THEN
        SELECT CASE NEW.environment WHEN 'DEV' THEN b.dev_environment
            WHEN 'SIT' THEN b.sit_environment WHEN 'UAT' THEN b.uat_environment END
        INTO physical_environment FROM boards b WHERE b.id = NEW.board_id;
    END IF;
    SELECT t.target_id, t.release_target
    INTO target_id, formal
    FROM orchestration_line_target_names t
    WHERE (t.board_id, t.config_revision, t.target_environment) =
          (NEW.board_id, NEW.config_revision, physical_environment)
      AND (NEW.target_id IS NULL OR t.target_id = NEW.target_id);
    NEW.target_config := orchestration_target_config(NEW.board_id, NEW.config_revision,
        COALESCE(target_id, NEW.target_id, lower(NEW.environment)), physical_environment, NEW.success_ref, formal)
        || jsonb_build_object('successRef', NEW.success_ref);
    RETURN NEW;
END
$$;

CREATE TRIGGER pin_orchestration_target_config BEFORE INSERT OR UPDATE OF target_config ON orchestration_runs
    FOR EACH ROW EXECUTE FUNCTION pin_orchestration_target_config();

CREATE VIEW deployment_line_automatic_stages AS
    SELECT s.*
    FROM deployment_line_stages s
    JOIN boards b ON b.id = s.board_id
    JOIN deployment_line_configs c ON (c.board_id, c.revision) = (s.board_id, s.config_revision)
    JOIN orchestration_line_target_names target
      ON (target.board_id, target.config_revision, target.target_id) = (s.board_id, s.config_revision, s.target_id)
    CROSS JOIN LATERAL jsonb_array_elements(c.topology->'targets') AS entry(data)
    WHERE s.kind = 'deploy' AND entry.data->>'id' = s.target_id
      AND NOT target.release_target AND target.target_environment <> b.production_environment
      AND COALESCE(entry.data->'ci'->>'triggerMode', 'after_merge') = 'after_merge';

CREATE OR REPLACE FUNCTION queue_deployment_line_rebuild(p_board uuid, p_line text, p_stage text, p_batch uuid, changed_at timestamptz)
RETURNS void LANGUAGE sql AS $$
    INSERT INTO deployment_line_rebuild_intents AS pending (
        board_id, line_id, stage_id, release_list_id, target_id, config_revision, source_revision,
        first_changed_at, last_changed_at, ready_at
    )
    SELECT b.id, s.line_id, s.stage_id, p_batch, s.target_id, s.config_revision, b.lines_revision,
           changed_at, changed_at, changed_at + make_interval(secs => LEAST(b.debounce_seconds, b.debounce_max_seconds))
    FROM boards b JOIN deployment_line_automatic_stages s ON s.board_id = b.id
    WHERE b.id = p_board AND (s.line_id, s.stage_id) = (p_line, p_stage)
      AND (p_batch IS NULL OR EXISTS (SELECT 1 FROM board_lists l JOIN deployment_line_release_batches batch
            ON (l.board_id, l.id) = (batch.board_id, batch.list_id)
            WHERE (batch.board_id, batch.list_id, batch.line_id, batch.stage_id) = (p_board, p_batch, p_line, p_stage)
              AND l.archived_at IS NULL))
    ON CONFLICT (board_id, line_id, stage_id, release_list_id) DO UPDATE SET
        target_id = EXCLUDED.target_id,
        config_revision = EXCLUDED.config_revision,
        source_revision = EXCLUDED.source_revision,
        first_changed_at = LEAST(pending.first_changed_at, EXCLUDED.first_changed_at),
        last_changed_at = GREATEST(pending.last_changed_at, EXCLUDED.last_changed_at),
        ready_at = (SELECT LEAST(
            GREATEST(pending.last_changed_at, EXCLUDED.last_changed_at) + make_interval(secs => b.debounce_seconds),
            LEAST(pending.first_changed_at, EXCLUDED.first_changed_at) + make_interval(secs => b.debounce_max_seconds))
            FROM boards b WHERE b.id = p_board)
$$;

CREATE OR REPLACE VIEW orchestration_queue AS
    SELECT intents.*, COALESCE(l.release_key, '') AS release_key, target.environment,
           row_number() OVER (PARTITION BY intents.board_id, target.environment
               ORDER BY intents.ready_at, intents.first_changed_at, intents.list_id) AS queue_position
      FROM rebuild_intents intents
      JOIN board_lists l ON l.id = intents.list_id AND l.board_id = intents.board_id
      JOIN orchestration_legacy_bindings legacy ON legacy.list_id = l.id
      JOIN deployment_line_automatic_stages auto ON (auto.board_id, auto.line_id, auto.stage_id) =
           (legacy.board_id, legacy.line_id, legacy.stage_id)
      CROSS JOIN LATERAL (SELECT CASE l.kind WHEN 'release' THEN 'UAT'
                                 WHEN 'sit' THEN 'SIT' WHEN 'dev' THEN 'DEV' END AS environment) target
     WHERE l.archived_at IS NULL AND target.environment IS NOT NULL;

CREATE OR REPLACE FUNCTION repin_deployment_line_intents() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM deployment_line_rebuild_intents i WHERE i.board_id = NEW.id AND NOT EXISTS (
        SELECT 1 FROM deployment_line_automatic_stages s WHERE (s.board_id, s.line_id, s.stage_id) =
            (i.board_id, i.line_id, i.stage_id)
    );
    DELETE FROM rebuild_intents i USING deployment_line_legacy_destinations d
    WHERE i.board_id = NEW.id AND (d.board_id, d.list_id) = (i.board_id, i.list_id)
      AND NOT EXISTS (SELECT 1 FROM deployment_line_automatic_stages s
        WHERE (s.board_id, s.line_id, s.stage_id) = (d.board_id, d.line_id, d.stage_id));
    UPDATE deployment_line_rebuild_intents i
    SET target_id = s.target_id, config_revision = s.config_revision, source_revision = NEW.lines_revision
    FROM deployment_line_automatic_stages s
    WHERE i.board_id = NEW.id AND (s.board_id, s.line_id, s.stage_id) = (i.board_id, i.line_id, i.stage_id);
    RETURN NULL;
END
$$;

DROP TRIGGER repin_deployment_line_intents ON boards;
CREATE TRIGGER repin_deployment_line_intents AFTER UPDATE ON boards
    FOR EACH ROW WHEN ((NEW.lines_config_revision, NEW.production_environment)
        IS DISTINCT FROM (OLD.lines_config_revision, OLD.production_environment))
    EXECUTE FUNCTION repin_deployment_line_intents();

CREATE OR REPLACE FUNCTION update_deployment_line_legacy_mapping() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    topology jsonb;
    without_ci jsonb;
    next_topology jsonb;
BEGIN
    NEW.lines_revision := NEW.lines_revision + 1;
    SELECT c.topology INTO topology FROM deployment_line_configs c
    WHERE (c.board_id, c.revision) = (OLD.id, OLD.lines_config_revision);
    SELECT jsonb_set(topology, '{targets}', jsonb_agg(target - 'ci' ORDER BY ordinal))
    INTO without_ci FROM jsonb_array_elements(topology->'targets') WITH ORDINALITY AS item(target, ordinal);
    IF without_ci = default_deployment_line_topology(OLD.dev_environment, OLD.sit_environment,
                                                     OLD.uat_environment, OLD.production_environment) THEN
        next_topology := default_deployment_line_topology(NEW.dev_environment, NEW.sit_environment,
                                                           NEW.uat_environment, NEW.production_environment);
        SELECT jsonb_set(next_topology, '{targets}', jsonb_agg(
            CASE WHEN previous.data ? 'ci' THEN target || jsonb_build_object('ci', previous.data->'ci') ELSE target END
            ORDER BY ordinal))
        INTO next_topology FROM jsonb_array_elements(next_topology->'targets') WITH ORDINALITY AS next(target, ordinal)
        LEFT JOIN LATERAL jsonb_array_elements(topology->'targets') AS previous(data) ON previous.data->>'id' = next.target->>'id';
        NEW.lines_config_revision := OLD.lines_config_revision + 1;
        INSERT INTO deployment_line_configs (board_id, revision, topology) VALUES (NEW.id, NEW.lines_config_revision, next_topology);
    END IF;
    RETURN NEW;
END
$$;
