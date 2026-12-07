-- 看板治理政策。revision 供設定畫面比對，與看板內容的修訂版分開計算。
ALTER TABLE boards
    ADD COLUMN require_second_approver boolean NOT NULL DEFAULT false,
    ADD COLUMN governance_revision bigint NOT NULL DEFAULT 1;
