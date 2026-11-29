CREATE INDEX cards_active_board_ticket_idx ON cards (board_id, ticket_key) WHERE archived_at IS NULL;

CREATE TABLE release_archive_ticket_cards (
    archive_id uuid NOT NULL REFERENCES release_archives (id) ON DELETE CASCADE,
    position bigint NOT NULL,
    board_id uuid NOT NULL,
    ticket_key text NOT NULL,
    branch_ref text NOT NULL,
    PRIMARY KEY (archive_id, position)
);

CREATE INDEX release_archive_ticket_cards_board_key_idx ON release_archive_ticket_cards (board_id, ticket_key);

CREATE FUNCTION release_archive_ticket_cards_from_snapshot(archive_snapshot jsonb)
RETURNS TABLE ("position" bigint, ticket_key text, branch_ref text) LANGUAGE sql IMMUTABLE AS $$
    SELECT card.position, card.data->>'ticketKey', card.data->>'branchRef'
    FROM jsonb_array_elements(CASE WHEN jsonb_typeof(archive_snapshot->'cards') = 'array'
                                  THEN archive_snapshot->'cards' ELSE '[]'::jsonb END)
         WITH ORDINALITY AS card(data, position)
    WHERE card.data->>'ticketKey' IS NOT NULL AND card.data->>'branchRef' IS NOT NULL
$$;

CREATE FUNCTION refresh_release_archive_ticket_cards() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        DELETE FROM release_archive_ticket_cards WHERE archive_id = OLD.id;
    END IF;
    INSERT INTO release_archive_ticket_cards (archive_id, position, board_id, ticket_key, branch_ref)
    SELECT NEW.id, c.position, NEW.board_id, c.ticket_key, c.branch_ref
    FROM release_archive_ticket_cards_from_snapshot(NEW.snapshot) c;
    RETURN NULL;
END
$$;

CREATE TRIGGER release_archive_ticket_cards_changed AFTER INSERT OR UPDATE OF board_id, snapshot ON release_archives
    FOR EACH ROW EXECUTE FUNCTION refresh_release_archive_ticket_cards();

-- Backfill published snapshots while the trigger installation holds the lock on archive writes.
INSERT INTO release_archive_ticket_cards (archive_id, position, board_id, ticket_key, branch_ref)
SELECT a.id, c.position, a.board_id, c.ticket_key, c.branch_ref
FROM release_archives a CROSS JOIN LATERAL release_archive_ticket_cards_from_snapshot(a.snapshot) c;
