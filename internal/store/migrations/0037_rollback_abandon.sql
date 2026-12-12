-- 0031 的 status 對應退版階段。沿用原欄位及預設值，API 仍回傳 status。
ALTER TABLE release_rollbacks RENAME COLUMN status TO phase;
ALTER TABLE release_rollbacks
    DROP CONSTRAINT release_rollbacks_status_check,
    ADD COLUMN abandoned_at timestamptz,
    ADD COLUMN abandoned_by text,
    ADD COLUMN abandoned_reason text,
    ADD CHECK (phase IN ('queued', 'preparing', 'deploying', 'unknown', 'succeeded', 'failed', 'abandoned')),
    ADD CHECK (phase NOT IN ('unknown', 'abandoned') OR operation_id IS NOT NULL),
    ADD CHECK (phase <> 'abandoned' OR (
        abandoned_at IS NOT NULL AND abandoned_by IS NOT NULL AND
        abandoned_reason IS NOT NULL AND char_length(btrim(abandoned_reason)) BETWEEN 1 AND 500
    ));

UPDATE release_rollbacks SET phase = 'unknown'
WHERE phase = 'deploying' AND code = 'production_lookup_pending';

DROP INDEX release_rollbacks_one_open_board;
CREATE UNIQUE INDEX release_rollbacks_one_open_board ON release_rollbacks (board_id)
    WHERE phase IN ('queued', 'preparing', 'deploying', 'unknown');
