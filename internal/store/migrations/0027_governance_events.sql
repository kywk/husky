-- 發版治理稽核事件。只新增，不更新或刪除。
CREATE TABLE governance_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    -- NULL 表示整個工作區的異動，例如工作區 GitLab 連線。
    board_id uuid REFERENCES boards (id),
    at timestamptz NOT NULL DEFAULT clock_timestamp(),
    actor_id text NOT NULL CHECK (actor_id <> ''),
    -- 寫入當下的顯示名稱；非具名身分為空字串。
    actor_name text NOT NULL,
    -- 只限制格式，新增事件類型不需要 migration。
    action text NOT NULL CHECK (action ~ '^[a-z_]+\.[a-z_]+$'),
    subject_id text NOT NULL,
    detail jsonb NOT NULL CHECK (jsonb_typeof(detail) = 'object')
);

CREATE INDEX governance_events_board
    ON governance_events (board_id, at DESC, id DESC) WHERE board_id IS NOT NULL;
CREATE INDEX governance_events_workspace
    ON governance_events (workspace_id, at DESC, id DESC) WHERE board_id IS NULL;

CREATE FUNCTION governance_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'governance_events is append-only';
END
$$;

CREATE TRIGGER governance_events_append_only
    BEFORE UPDATE OR DELETE ON governance_events
    FOR EACH ROW EXECUTE FUNCTION governance_events_append_only();
