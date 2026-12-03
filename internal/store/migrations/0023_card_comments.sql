CREATE TABLE card_comments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id uuid NOT NULL,
    card_id uuid NOT NULL,
    author_id uuid NOT NULL REFERENCES users(id),
    author_display_name text NOT NULL,
    client_request_id uuid NOT NULL,
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 4000),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (board_id, card_id) REFERENCES cards(board_id, id),
    UNIQUE (board_id, card_id, author_id, client_request_id)
);

CREATE INDEX card_comments_page ON card_comments (board_id, card_id, created_at, id);
