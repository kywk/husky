-- 發版凍結期。取消只標記，不刪除紀錄。
CREATE TABLE release_freezes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    -- NULL 表示整個工作區。
    board_id uuid REFERENCES boards (id),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    reason text NOT NULL CHECK (reason <> ''),
    created_by text NOT NULL CHECK (created_by <> ''),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    cancelled_at timestamptz,
    cancelled_by text,
    cancel_reason text,
    CHECK (ends_at > starts_at),
    CHECK (num_nulls(cancelled_at, cancelled_by, cancel_reason) IN (0, 3))
);

CREATE INDEX release_freezes_open
    ON release_freezes (workspace_id, ends_at) WHERE cancelled_at IS NULL;
