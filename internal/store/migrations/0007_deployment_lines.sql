ALTER TABLE boards
    ADD COLUMN lines_revision bigint NOT NULL DEFAULT 1 CHECK (lines_revision > 0),
    ADD COLUMN lines_config_revision bigint NOT NULL DEFAULT 1 CHECK (lines_config_revision > 0);

CREATE TABLE deployment_line_configs (
    board_id uuid NOT NULL REFERENCES boards (id),
    revision bigint NOT NULL CHECK (revision > 0),
    topology jsonb NOT NULL CHECK (topology ?& ARRAY['lines', 'targets'] AND
        jsonb_typeof(topology->'lines') = 'array' AND jsonb_typeof(topology->'targets') = 'array'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (board_id, revision)
);

CREATE FUNCTION default_deployment_line_topology(dev text, sit text, uat text, prod text)
RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
    -- Existing settings can map several logical environments to the same GitLab name.
    WITH mappings(id, name, environment, priority) AS (
        VALUES ('dev', 'DEV', dev, 3), ('sit', 'SIT', sit, 2),
               ('uat', 'UAT', uat, 1), ('prod', 'PROD', prod, 4)
    ), physical AS (
        SELECT DISTINCT ON (environment) id, name, environment, priority
        FROM mappings WHERE environment <> '' ORDER BY environment, priority
    ), ids AS (
        SELECT (SELECT id FROM physical WHERE environment = dev) AS dev_id,
               (SELECT id FROM physical WHERE environment = sit) AS sit_id,
               (SELECT id FROM physical WHERE environment = uat) AS uat_id,
               (SELECT id FROM physical WHERE environment = NULLIF(prod, '')) AS prod_id
    )
    SELECT jsonb_build_object(
        'lines', jsonb_build_array(jsonb_build_object('id', 'default', 'name', '預設', 'stages', jsonb_build_array(
            jsonb_strip_nulls(jsonb_build_object('id', 'dev', 'name', 'DEV', 'kind', 'deploy', 'targetId', dev_id,
                'upstreamTargetId', CASE WHEN dev_id NOT IN (sit_id, uat_id) THEN sit_id END)),
            jsonb_strip_nulls(jsonb_build_object('id', 'sit', 'name', 'SIT', 'kind', 'deploy', 'targetId', sit_id,
                'upstreamTargetId', CASE WHEN sit_id <> uat_id THEN uat_id END)),
            jsonb_build_object('id', 'uat', 'name', 'UAT', 'kind', 'deploy', 'targetId', uat_id),
            jsonb_strip_nulls(jsonb_build_object('id', 'release', 'name', '正式發版', 'kind', 'release', 'targetId', prod_id))
        ))),
        'targets', (SELECT jsonb_agg(jsonb_build_object('id', id, 'name', name, 'environment', environment)
                                   ORDER BY CASE priority WHEN 4 THEN 4 ELSE 4 - priority END) FROM physical)
    ) FROM ids
$$;

INSERT INTO deployment_line_configs (board_id, revision, topology)
SELECT id, 1, default_deployment_line_topology(dev_environment, sit_environment, uat_environment, production_environment)
FROM boards;

ALTER TABLE boards ADD CONSTRAINT boards_lines_config_fkey
    FOREIGN KEY (id, lines_config_revision) REFERENCES deployment_line_configs (board_id, revision)
    DEFERRABLE INITIALLY DEFERRED;

CREATE FUNCTION initialize_deployment_lines() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO deployment_line_configs (board_id, revision, topology)
    VALUES (NEW.id, 1, default_deployment_line_topology(NEW.dev_environment, NEW.sit_environment,
                                                       NEW.uat_environment, NEW.production_environment));
    RETURN NULL;
END
$$;

CREATE TRIGGER initialize_deployment_lines AFTER INSERT ON boards
    FOR EACH ROW EXECUTE FUNCTION initialize_deployment_lines();

CREATE VIEW deployment_line_stages AS
SELECT b.id AS board_id, config.revision AS config_revision, line->>'id' AS line_id,
       stage->>'id' AS stage_id, stage->>'kind' AS kind, stage->>'targetId' AS target_id,
       stage->>'upstreamTargetId' AS upstream_target_id
FROM boards b JOIN deployment_line_configs config ON (config.board_id, config.revision) = (b.id, b.lines_config_revision)
CROSS JOIN LATERAL jsonb_array_elements(config.topology->'lines') AS line
CROSS JOIN LATERAL jsonb_array_elements(line->'stages') AS stage;

CREATE TABLE deployment_line_release_batches (
    board_id uuid NOT NULL,
    list_id uuid NOT NULL,
    line_id text NOT NULL DEFAULT 'default',
    stage_id text NOT NULL DEFAULT 'uat',
    release_stage_id text NOT NULL DEFAULT 'release',
    PRIMARY KEY (board_id, list_id),
    UNIQUE (board_id, list_id, line_id, stage_id),
    FOREIGN KEY (board_id, list_id) REFERENCES board_lists (board_id, id)
);

INSERT INTO deployment_line_release_batches (board_id, list_id)
SELECT board_id, id FROM board_lists WHERE kind = 'release';

CREATE VIEW deployment_line_legacy_destinations AS
SELECT l.board_id, l.id AS list_id, s.line_id, s.stage_id,
       CASE WHEN l.kind = 'release' THEN l.id END AS release_list_id
FROM board_lists l JOIN deployment_line_stages s ON s.board_id = l.board_id AND s.line_id = 'default'
    AND s.stage_id = CASE WHEN l.kind = 'release' THEN 'uat' ELSE l.kind END AND s.kind = 'deploy'
LEFT JOIN deployment_line_release_batches batch ON (batch.board_id, batch.list_id) = (l.board_id, l.id)
WHERE l.archived_at IS NULL AND l.kind <> 'local'
  AND (l.kind <> 'release' OR (batch.line_id, batch.stage_id) = ('default', 'uat'));

ALTER TABLE cards ADD CONSTRAINT cards_board_id_id_key UNIQUE (board_id, id);

CREATE TABLE deployment_line_assignments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id uuid NOT NULL,
    card_id uuid NOT NULL,
    line_id text NOT NULL,
    stage_id text NOT NULL,
    release_list_id uuid,
    position bigint NOT NULL CHECK (position >= 0),
    legacy_list_id uuid,
    FOREIGN KEY (board_id, card_id) REFERENCES cards (board_id, id) ON DELETE CASCADE,
    FOREIGN KEY (board_id, release_list_id, line_id, stage_id)
        REFERENCES deployment_line_release_batches (board_id, list_id, line_id, stage_id),
    FOREIGN KEY (board_id, legacy_list_id) REFERENCES board_lists (board_id, id),
    UNIQUE NULLS NOT DISTINCT (board_id, card_id, line_id, stage_id, release_list_id),
    CHECK (release_list_id IS NOT NULL OR (line_id, stage_id) <> ('default', 'uat'))
);

CREATE UNIQUE INDEX deployment_line_assignments_legacy_card_idx
    ON deployment_line_assignments (board_id, card_id) WHERE legacy_list_id IS NOT NULL;
CREATE INDEX deployment_line_assignments_destination_idx
    ON deployment_line_assignments (board_id, line_id, stage_id, release_list_id, position, id);

INSERT INTO deployment_line_assignments (board_id, card_id, line_id, stage_id, release_list_id, position, legacy_list_id)
SELECT c.board_id, c.id, d.line_id, d.stage_id, d.release_list_id,
       row_number() OVER (PARTITION BY c.list_id ORDER BY c.position, c.id) - 1, c.list_id
FROM cards c JOIN deployment_line_legacy_destinations d ON (d.board_id, d.list_id) = (c.board_id, c.list_id)
WHERE c.archived_at IS NULL;

CREATE TABLE deployment_line_rebuild_intents (
    board_id uuid NOT NULL,
    line_id text NOT NULL,
    stage_id text NOT NULL,
    release_list_id uuid,
    target_id text NOT NULL,
    config_revision bigint NOT NULL,
    source_revision bigint NOT NULL CHECK (source_revision > 0),
    first_changed_at timestamptz NOT NULL,
    last_changed_at timestamptz NOT NULL,
    ready_at timestamptz NOT NULL,
    FOREIGN KEY (board_id, config_revision) REFERENCES deployment_line_configs (board_id, revision),
    FOREIGN KEY (board_id, release_list_id, line_id, stage_id)
        REFERENCES deployment_line_release_batches (board_id, list_id, line_id, stage_id),
    UNIQUE NULLS NOT DISTINCT (board_id, line_id, stage_id, release_list_id),
    CHECK (first_changed_at <= last_changed_at),
    CHECK (release_list_id IS NOT NULL OR (line_id, stage_id) <> ('default', 'uat'))
);

CREATE INDEX deployment_line_rebuild_intents_ready_idx
    ON deployment_line_rebuild_intents (ready_at, board_id, target_id);

-- Callers hold the board row lock for the change and the queue write.
CREATE FUNCTION queue_deployment_line_rebuild(p_board uuid, p_line text, p_stage text, p_batch uuid, changed_at timestamptz)
RETURNS void LANGUAGE sql AS $$
    INSERT INTO deployment_line_rebuild_intents AS pending (
        board_id, line_id, stage_id, release_list_id, target_id, config_revision, source_revision,
        first_changed_at, last_changed_at, ready_at
    )
    SELECT b.id, s.line_id, s.stage_id, p_batch, s.target_id, s.config_revision, b.lines_revision,
           changed_at, changed_at, changed_at + make_interval(secs => LEAST(b.debounce_seconds, b.debounce_max_seconds))
    FROM boards b JOIN deployment_line_stages s ON s.board_id = b.id
    WHERE b.id = p_board AND (s.line_id, s.stage_id, s.kind) = (p_line, p_stage, 'deploy')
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

-- Refill legacy positions in physical list order, with supplemental assignments
-- retaining their relative positions. Normalize positions after removals.
CREATE FUNCTION order_legacy_deployment_line_assignments(p_board uuid, p_line text, p_stage text, p_batch uuid)
RETURNS void LANGUAGE sql AS $$
    WITH slots AS (
        SELECT a.id, a.position, a.legacy_list_id,
               row_number() OVER (ORDER BY a.position, a.id) - 1 AS new_position,
               row_number() OVER (PARTITION BY a.legacy_list_id ORDER BY a.position, a.id) AS legacy_rank
        FROM deployment_line_assignments a
        WHERE (a.board_id, a.line_id, a.stage_id) = (p_board, p_line, p_stage)
          AND a.release_list_id IS NOT DISTINCT FROM p_batch
    ), physical AS (
        SELECT s.id, s.legacy_list_id, row_number() OVER (PARTITION BY s.legacy_list_id ORDER BY c.position, c.id) AS legacy_rank
        FROM slots s JOIN deployment_line_assignments a ON a.id = s.id JOIN cards c ON c.id = a.card_id
        WHERE s.legacy_list_id IS NOT NULL
    ), desired AS (
        SELECT COALESCE(physical.id, slots.id) AS id, slots.new_position
        FROM slots LEFT JOIN physical USING (legacy_list_id, legacy_rank)
    )
    UPDATE deployment_line_assignments a SET position = desired.new_position
    FROM desired WHERE a.id = desired.id AND a.position IS DISTINCT FROM desired.new_position
$$;

CREATE FUNCTION sync_deployment_line_cards(p_board uuid, placement_cards uuid[], content_cards uuid[], changed_at timestamptz)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    previous deployment_line_assignments[];
    placement record;
    affected record;
BEGIN
    SELECT array_agg(a) INTO previous FROM deployment_line_assignments a
    WHERE a.board_id = p_board AND (a.card_id = ANY(content_cards)
        OR (a.card_id = ANY(placement_cards) AND a.legacy_list_id IS NOT NULL));

    DELETE FROM deployment_line_assignments a USING cards c
    WHERE (a.board_id, a.card_id) = (c.board_id, c.id) AND a.board_id = p_board
      AND c.id = ANY(placement_cards) AND c.archived_at IS NOT NULL;

    FOR placement IN
        SELECT c.id AS card_id, d.* FROM cards c LEFT JOIN deployment_line_legacy_destinations d
          ON (d.board_id, d.list_id) = (c.board_id, c.list_id)
        WHERE c.board_id = p_board AND c.id = ANY(placement_cards) AND c.archived_at IS NULL
    LOOP
        IF placement.list_id IS NULL THEN
            DELETE FROM deployment_line_assignments a
            WHERE (a.board_id, a.card_id) = (p_board, placement.card_id) AND a.legacy_list_id IS NOT NULL;
        ELSE
            -- A legacy move can enter a destination already assigned by the lines API.
            DELETE FROM deployment_line_assignments a
            WHERE (a.board_id, a.card_id) = (p_board, placement.card_id)
              AND a.legacy_list_id <> placement.list_id
              AND EXISTS (SELECT 1 FROM deployment_line_assignments d
                  WHERE (d.board_id, d.card_id, d.line_id, d.stage_id) =
                        (p_board, placement.card_id, placement.line_id, placement.stage_id)
                    AND d.release_list_id IS NOT DISTINCT FROM placement.release_list_id);

            UPDATE deployment_line_assignments a
            SET line_id = placement.line_id, stage_id = placement.stage_id, release_list_id = placement.release_list_id,
                legacy_list_id = placement.list_id, position = (
                    SELECT COALESCE(max(d.position) + 1, 0) FROM deployment_line_assignments d
                    WHERE (d.board_id, d.line_id, d.stage_id) = (p_board, placement.line_id, placement.stage_id)
                      AND d.release_list_id IS NOT DISTINCT FROM placement.release_list_id
                )
            WHERE (a.board_id, a.card_id) = (p_board, placement.card_id) AND a.legacy_list_id <> placement.list_id;
            IF NOT FOUND THEN
                INSERT INTO deployment_line_assignments AS a (
                    board_id, card_id, line_id, stage_id, release_list_id, position, legacy_list_id
                )
                SELECT p_board, placement.card_id, placement.line_id, placement.stage_id, placement.release_list_id,
                       COALESCE(max(d.position) + 1, 0), placement.list_id
                FROM deployment_line_assignments d
                WHERE (d.board_id, d.line_id, d.stage_id) = (p_board, placement.line_id, placement.stage_id)
                  AND d.release_list_id IS NOT DISTINCT FROM placement.release_list_id
                ON CONFLICT (board_id, card_id, line_id, stage_id, release_list_id) DO UPDATE
                SET legacy_list_id = EXCLUDED.legacy_list_id WHERE a.legacy_list_id IS NULL;
            END IF;
        END IF;
    END LOOP;

    FOR affected IN
        SELECT line_id, stage_id, release_list_id FROM unnest(previous)
        UNION
        SELECT a.line_id, a.stage_id, a.release_list_id FROM deployment_line_assignments a
        WHERE a.board_id = p_board AND (a.card_id = ANY(content_cards)
            OR (a.card_id = ANY(placement_cards) AND a.legacy_list_id IS NOT NULL))
    LOOP
        IF cardinality(placement_cards) > 0 THEN
            PERFORM order_legacy_deployment_line_assignments(p_board, affected.line_id, affected.stage_id, affected.release_list_id);
        END IF;
        PERFORM queue_deployment_line_rebuild(p_board, affected.line_id, affected.stage_id, affected.release_list_id, changed_at);
    END LOOP;
END
$$;

CREATE FUNCTION deployment_line_cards_changed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    changed record;
BEGIN
    IF TG_OP = 'INSERT' THEN
        FOR changed IN SELECT board_id, array_agg(id) AS cards FROM new_cards GROUP BY board_id ORDER BY board_id LOOP
            UPDATE boards SET lines_revision = lines_revision + 1 WHERE id = changed.board_id;
            PERFORM sync_deployment_line_cards(changed.board_id, changed.cards, ARRAY[]::uuid[], statement_timestamp());
        END LOOP;
    ELSE
        FOR changed IN
            SELECT n.board_id,
                   array_agg(n.id) FILTER (WHERE (n.list_id, n.position, n.archived_at) IS DISTINCT FROM
                                                (o.list_id, o.position, o.archived_at)) AS placement_cards,
                   array_agg(n.id) FILTER (WHERE (n.sha, n.branch_present, n.archived_at) IS DISTINCT FROM
                                                (o.sha, o.branch_present, o.archived_at)) AS content_cards
            FROM new_cards n JOIN old_cards o ON n.id = o.id
            WHERE (n.list_id, n.position, n.archived_at, n.sha, n.branch_present) IS DISTINCT FROM
                  (o.list_id, o.position, o.archived_at, o.sha, o.branch_present)
            GROUP BY n.board_id ORDER BY n.board_id
        LOOP
            UPDATE boards SET lines_revision = lines_revision + 1 WHERE id = changed.board_id;
            PERFORM sync_deployment_line_cards(changed.board_id, COALESCE(changed.placement_cards, ARRAY[]::uuid[]),
                                               COALESCE(changed.content_cards, ARRAY[]::uuid[]), statement_timestamp());
        END LOOP;
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER deployment_line_cards_inserted AFTER INSERT ON cards
    REFERENCING NEW TABLE AS new_cards FOR EACH STATEMENT EXECUTE FUNCTION deployment_line_cards_changed();
CREATE TRIGGER deployment_line_cards_updated AFTER UPDATE ON cards
    REFERENCING OLD TABLE AS old_cards NEW TABLE AS new_cards FOR EACH STATEMENT EXECUTE FUNCTION deployment_line_cards_changed();

CREATE FUNCTION deployment_line_release_batch_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO deployment_line_release_batches (board_id, list_id) VALUES (NEW.board_id, NEW.id);
        UPDATE boards SET lines_revision = lines_revision + 1 WHERE id = NEW.board_id;
    ELSIF NEW.archived_at IS DISTINCT FROM OLD.archived_at THEN
        UPDATE boards SET lines_revision = lines_revision + 1 WHERE id = NEW.board_id;
        IF NEW.archived_at IS NOT NULL THEN
            DELETE FROM deployment_line_assignments WHERE board_id = NEW.board_id AND release_list_id = NEW.id;
            DELETE FROM deployment_line_rebuild_intents WHERE board_id = NEW.board_id AND release_list_id = NEW.id;
        END IF;
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER deployment_line_release_batch_changed AFTER INSERT OR UPDATE OF archived_at ON board_lists
    FOR EACH ROW WHEN (NEW.kind = 'release') EXECUTE FUNCTION deployment_line_release_batch_changed();

CREATE FUNCTION update_deployment_line_legacy_mapping() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    topology jsonb;
BEGIN
    NEW.lines_revision := NEW.lines_revision + 1;
    SELECT c.topology INTO topology FROM deployment_line_configs c
    WHERE (c.board_id, c.revision) = (OLD.id, OLD.lines_config_revision);
    IF topology = default_deployment_line_topology(OLD.dev_environment, OLD.sit_environment,
                                                   OLD.uat_environment, OLD.production_environment) THEN
        NEW.lines_config_revision := OLD.lines_config_revision + 1;
        INSERT INTO deployment_line_configs (board_id, revision, topology)
        VALUES (NEW.id, NEW.lines_config_revision, default_deployment_line_topology(NEW.dev_environment,
                NEW.sit_environment, NEW.uat_environment, NEW.production_environment));
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER update_deployment_line_legacy_mapping BEFORE UPDATE ON boards
    FOR EACH ROW WHEN ((NEW.dev_environment, NEW.sit_environment, NEW.uat_environment, NEW.production_environment)
        IS DISTINCT FROM (OLD.dev_environment, OLD.sit_environment, OLD.uat_environment, OLD.production_environment))
    EXECUTE FUNCTION update_deployment_line_legacy_mapping();

CREATE FUNCTION repin_deployment_line_intents() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM deployment_line_rebuild_intents i WHERE i.board_id = NEW.id AND NOT EXISTS (
        SELECT 1 FROM deployment_line_stages s WHERE (s.board_id, s.line_id, s.stage_id, s.kind) =
            (i.board_id, i.line_id, i.stage_id, 'deploy')
    );
    UPDATE deployment_line_rebuild_intents i
    SET target_id = s.target_id, config_revision = s.config_revision, source_revision = NEW.lines_revision
    FROM deployment_line_stages s
    WHERE i.board_id = NEW.id AND (s.board_id, s.line_id, s.stage_id, s.kind) = (i.board_id, i.line_id, i.stage_id, 'deploy');
    RETURN NULL;
END
$$;

CREATE TRIGGER repin_deployment_line_intents AFTER UPDATE ON boards
    FOR EACH ROW WHEN (NEW.lines_config_revision IS DISTINCT FROM OLD.lines_config_revision)
    EXECUTE FUNCTION repin_deployment_line_intents();

CREATE TABLE deployment_line_assignment_changes (
    board_id uuid NOT NULL REFERENCES boards (id),
    revision bigint NOT NULL CHECK (revision > 0),
    card_id uuid NOT NULL,
    actor_id text NOT NULL,
    operation text NOT NULL CHECK (operation IN ('add', 'move')),
    source jsonb,
    destinations jsonb NOT NULL,
    changed_at timestamptz NOT NULL,
    PRIMARY KEY (board_id, revision)
);

ALTER TABLE orchestration_runs ADD COLUMN config_revision bigint,
    ADD CONSTRAINT orchestration_runs_lines_config_fkey
    FOREIGN KEY (board_id, config_revision) REFERENCES deployment_line_configs (board_id, revision);

CREATE FUNCTION pin_orchestration_line_config() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.config_revision IS NULL THEN
        SELECT lines_config_revision INTO NEW.config_revision FROM boards WHERE id = NEW.board_id;
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER pin_orchestration_line_config BEFORE INSERT ON orchestration_runs
    FOR EACH ROW EXECUTE FUNCTION pin_orchestration_line_config();
