ALTER TABLE cards
    ADD COLUMN archived_reason text NOT NULL DEFAULT '',
    ADD COLUMN archived_by text NOT NULL DEFAULT '';
