CREATE TABLE card_moves (
    board_id uuid NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
    board_revision bigint NOT NULL CHECK (board_revision > 0),
    card_id uuid NOT NULL,
    actor_id text NOT NULL,
    from_list_id uuid NOT NULL,
    to_list_id uuid NOT NULL,
    from_position bigint NOT NULL CHECK (from_position >= 0),
    to_position bigint NOT NULL CHECK (to_position >= 0),
    moved_at timestamptz NOT NULL,
    PRIMARY KEY (board_id, board_revision)
);
