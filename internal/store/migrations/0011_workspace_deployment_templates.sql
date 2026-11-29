ALTER TABLE workspace_memberships ADD COLUMN role text NOT NULL DEFAULT 'member'
    CHECK (role IN ('member', 'admin'));

CREATE TABLE workspace_deployment_templates (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    latest_version bigint NOT NULL CHECK (latest_version > 0),
    UNIQUE (workspace_id, id)
);

CREATE TABLE workspace_deployment_template_versions (
    template_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    version bigint NOT NULL CHECK (version > 0),
    name text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 200),
    configuration jsonb NOT NULL CHECK (jsonb_typeof(configuration) = 'object'),
    created_by text NOT NULL CHECK (btrim(created_by) <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (template_id, version),
    UNIQUE (workspace_id, template_id, version),
    FOREIGN KEY (workspace_id, template_id) REFERENCES workspace_deployment_templates (workspace_id, id)
);

ALTER TABLE workspace_deployment_templates ADD FOREIGN KEY (id, latest_version)
    REFERENCES workspace_deployment_template_versions (template_id, version) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE workspaces ADD COLUMN default_deployment_template_id uuid,
    ADD FOREIGN KEY (id, default_deployment_template_id) REFERENCES workspace_deployment_templates (workspace_id, id);

ALTER TABLE boards ADD UNIQUE (workspace_id, id);

CREATE TABLE board_deployment_template_applications (
    board_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    applied_revision bigint NOT NULL CHECK (applied_revision > 0),
    config_revision bigint NOT NULL,
    template_id uuid NOT NULL,
    template_version bigint NOT NULL,
    applied_by text NOT NULL CHECK (btrim(applied_by) <> ''),
    applied_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (board_id, applied_revision),
    FOREIGN KEY (board_id, config_revision) REFERENCES deployment_line_configs (board_id, revision),
    FOREIGN KEY (workspace_id, board_id) REFERENCES boards (workspace_id, id),
    FOREIGN KEY (workspace_id, template_id, template_version)
        REFERENCES workspace_deployment_template_versions (workspace_id, template_id, version)
);

CREATE FUNCTION advance_deployment_line_branch_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.lines_revision := NEW.lines_revision + 1;
    RETURN NEW;
END
$$;

-- The existing legacy-mapping trigger already advances the revision when an environment changes.
CREATE TRIGGER advance_deployment_line_branch_revision BEFORE UPDATE ON boards
    FOR EACH ROW WHEN ((NEW.base_branch, NEW.ticket_branch_pattern) IS DISTINCT FROM
                       (OLD.base_branch, OLD.ticket_branch_pattern)
        AND (NEW.dev_environment, NEW.sit_environment, NEW.uat_environment, NEW.production_environment)
            IS NOT DISTINCT FROM (OLD.dev_environment, OLD.sit_environment, OLD.uat_environment, OLD.production_environment))
    EXECUTE FUNCTION advance_deployment_line_branch_revision();
