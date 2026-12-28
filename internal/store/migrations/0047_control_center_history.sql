-- 部署核對成功後不再改變。每筆只在成功當下收合一次，讀取總覽時不必重新展開全部組版快照。
-- 未收合的部署（進行中、結果未明、失敗、證據不符）仍由查詢即時判讀。
ALTER TABLE orchestration_deployments ADD COLUMN history_recorded boolean NOT NULL DEFAULT false;

-- 曾隨已核對版本到過某個實體環境的分支。單號取自當時快照，活動卡的現行單號於讀取時套用。
CREATE TABLE control_center_branch_history (
    board_id uuid NOT NULL REFERENCES boards (id),
    target_environment text NOT NULL,
    card_id uuid NOT NULL,
    branch_ref text NOT NULL,
    ticket_key text NOT NULL,
    PRIMARY KEY (board_id, card_id, target_environment, branch_ref, ticket_key)
);

-- 每個實體環境最近一次已核對的成功部署。正式環境只認發版，因此分開保存。
CREATE TABLE control_center_latest_successes (
    board_id uuid NOT NULL REFERENCES boards (id),
    target_environment text NOT NULL,
    publication boolean NOT NULL,
    operation_id text NOT NULL REFERENCES orchestration_deployments (operation_id),
    deployed_at timestamptz NOT NULL,
    attempt_order bigint NOT NULL,
    PRIMARY KEY (board_id, target_environment, publication)
);

-- 卡片須同時符合候選快照與該候選的合併步驟，才算包含在版本內。
CREATE VIEW control_center_candidate_branches AS
SELECT candidate.board_id, candidate.id AS candidate_id, m.card_id,
       card->>'branchRef' AS branch_ref, COALESCE(card->>'ticketKey', '') AS ticket_key
  FROM orchestration_runs candidate
 CROSS JOIN LATERAL jsonb_array_elements(
       CASE WHEN jsonb_typeof(candidate.snapshot->'cards') = 'array' THEN candidate.snapshot->'cards' ELSE '[]'::jsonb END
   ) card
  JOIN orchestration_merge_steps m ON m.run_id = candidate.id AND m.kind = 'card' AND m.status = 'merged'
   AND m.card_id::text = card->>'cardId' AND m.input_sha = card->>'sha'
 WHERE card->>'branchRef' LIKE 'refs/heads/_%';

INSERT INTO control_center_branch_history (board_id, target_environment, card_id, branch_ref, ticket_key)
SELECT DISTINCT v.board_id, v.target_environment, b.card_id, b.branch_ref, b.ticket_key
  FROM (SELECT DISTINCT board_id, target_environment, candidate_id FROM control_center_verified_deployments) v
  JOIN control_center_candidate_branches b USING (board_id, candidate_id);

INSERT INTO control_center_latest_successes (board_id, target_environment, publication, operation_id, deployed_at, attempt_order)
SELECT DISTINCT ON (board_id, target_environment, publication)
       board_id, target_environment, publication, operation_id, deployed_at, attempt_order
  FROM control_center_verified_deployments
 ORDER BY board_id, target_environment, publication, deployed_at DESC, attempt_order DESC, operation_id DESC;

UPDATE orchestration_deployments d SET history_recorded = true
  FROM control_center_verified_deployments v WHERE v.operation_id = d.operation_id;

CREATE FUNCTION control_center_record_history() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO control_center_branch_history (board_id, target_environment, card_id, branch_ref, ticket_key)
    SELECT DISTINCT v.board_id, v.target_environment, b.card_id, b.branch_ref, b.ticket_key
      FROM control_center_verified_deployments v
      JOIN control_center_candidate_branches b USING (board_id, candidate_id)
     WHERE v.operation_id = NEW.operation_id
     ORDER BY b.card_id, b.branch_ref, b.ticket_key
    ON CONFLICT DO NOTHING;

    INSERT INTO control_center_latest_successes AS latest
           (board_id, target_environment, publication, operation_id, deployed_at, attempt_order)
    SELECT board_id, target_environment, publication, operation_id, deployed_at, attempt_order
      FROM control_center_verified_deployments WHERE operation_id = NEW.operation_id
    ON CONFLICT (board_id, target_environment, publication) DO UPDATE
       SET operation_id = EXCLUDED.operation_id, deployed_at = EXCLUDED.deployed_at, attempt_order = EXCLUDED.attempt_order
     WHERE (EXCLUDED.deployed_at, EXCLUDED.attempt_order, EXCLUDED.operation_id) >
           (latest.deployed_at, latest.attempt_order, latest.operation_id);

    UPDATE orchestration_deployments d SET history_recorded = true
      FROM control_center_verified_deployments v
     WHERE d.operation_id = NEW.operation_id AND v.operation_id = d.operation_id;
    RETURN NULL;
END
$$;

CREATE TRIGGER control_center_history_recorded
    AFTER INSERT OR UPDATE OF status, evidence ON orchestration_deployments
    FOR EACH ROW WHEN (NEW.status = 'succeeded' AND NOT NEW.history_recorded)
    EXECUTE FUNCTION control_center_record_history();

CREATE INDEX orchestration_deployments_unrecorded ON orchestration_deployments (operation_id)
    WHERE NOT history_recorded AND status <> 'ci_failed';

-- 警示只看各階段最新一輪是否衝突，由衝突的組版反查即可，不必排序全部紀錄。
CREATE INDEX orchestration_runs_blocked ON orchestration_runs (board_id)
    WHERE status = 'blocked' AND candidate_run_id IS NULL;
