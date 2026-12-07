-- 退版只重新部署先前成功上線的產物，不改 main。
-- intent 隨不可變的派送請求保存，派送認領、CI 變數與通知以它分辨退版。
ALTER TABLE orchestration_dispatches
    ADD COLUMN intent text NOT NULL DEFAULT '' CHECK (intent IN ('', 'rollback'));

CREATE TABLE release_rollbacks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id uuid NOT NULL REFERENCES boards (id),
    archive_id uuid NOT NULL REFERENCES release_archives (id),
    run_id uuid NOT NULL,
    environment text NOT NULL CHECK (environment <> ''),
    target_environment text NOT NULL CHECK (target_environment <> ''),
    target_id text NOT NULL DEFAULT '',
    target_config jsonb,
    sha text NOT NULL CHECK (sha <> ''),
    artifact_id text NOT NULL CHECK (artifact_id <> ''),
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'preparing', 'deploying', 'succeeded', 'failed')),
    code text NOT NULL DEFAULT '',
    reason text NOT NULL DEFAULT '',
    request_reason text NOT NULL CHECK (request_reason <> ''),
    requested_by text NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    attempts integer NOT NULL DEFAULT 0,
    operation_id text,
    -- 結案後仍有排程表示暫存分支待清除。
    next_attempt_at timestamptz DEFAULT clock_timestamp(),
    lease_until timestamptz,
    generation bigint NOT NULL DEFAULT 0,
    CHECK (status <> 'deploying' OR operation_id IS NOT NULL),
    FOREIGN KEY (board_id, run_id) REFERENCES orchestration_runs (board_id, id),
    FOREIGN KEY (board_id, operation_id) REFERENCES orchestration_dispatches (board_id, operation_id)
);

CREATE UNIQUE INDEX release_rollbacks_one_open_board ON release_rollbacks (board_id)
    WHERE status IN ('queued', 'preparing', 'deploying');
CREATE INDEX release_rollbacks_history ON release_rollbacks (board_id, requested_at DESC, id);
CREATE INDEX release_rollbacks_ready ON release_rollbacks (next_attempt_at, id) WHERE next_attempt_at IS NOT NULL;
CREATE INDEX release_rollbacks_operation ON release_rollbacks (operation_id) WHERE operation_id IS NOT NULL;

-- 「正式環境落後 main」保留狀態，每個正式目標至多一筆未解除。
CREATE TABLE release_rollback_holds (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id uuid NOT NULL REFERENCES boards (id),
    rollback_id uuid NOT NULL REFERENCES release_rollbacks (id),
    target_environment text NOT NULL CHECK (target_environment <> ''),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    released_at timestamptz
);

CREATE UNIQUE INDEX release_rollback_holds_active ON release_rollback_holds (board_id, target_environment)
    WHERE released_at IS NULL;
