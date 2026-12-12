package board

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/provider"
	"husky/internal/store"
)

var snapshotRead = pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}

func readBoard(ctx context.Context, tx pgx.Tx, scope store.Board) (domain.Board, error) {
	board := domain.Board{ID: scope.ID, WorkspaceID: scope.WorkspaceID, Repository: scope.Repository}
	err := tx.QueryRow(ctx, `SELECT revision FROM boards WHERE id = $1 AND workspace_id = $2`,
		scope.ID, scope.WorkspaceID).Scan(&board.Revision)
	if err != nil {
		return domain.Board{}, err
	}
	rows, err := tx.Query(ctx, `
		SELECT l.id::text, l.kind, COALESCE(l.release_key, ''), l.revision,
		       CASE WHEN batch.list_id IS NOT NULL AND legacy.list_id IS NULL THEN jsonb_build_object(
		         'lineId', batch.line_id, 'stageId', batch.stage_id, 'releaseStageId', batch.release_stage_id) END,
		       COALESCE(NULLIF(l.priority, 'normal'), '')
		FROM board_lists l
		LEFT JOIN deployment_line_release_batches batch ON (batch.board_id,batch.list_id)=(l.board_id,l.id)
		LEFT JOIN orchestration_legacy_bindings legacy ON (legacy.board_id,legacy.list_id)=(l.board_id,l.id)
		WHERE l.board_id = $1 AND l.archived_at IS NULL ORDER BY l.position, l.id
	`, scope.ID)
	if err != nil {
		return domain.Board{}, err
	}
	board.Lists, err = pgx.AppendRows(make([]domain.List, 0), rows, func(row pgx.CollectableRow) (domain.List, error) {
		list := domain.List{Cards: make([]domain.Card, 0)}
		err := row.Scan(&list.ID, &list.Kind, &list.ReleaseKey, &list.Revision, &list.ReleaseScope, &list.Priority)
		return list, err
	})
	if err != nil {
		return domain.Board{}, err
	}
	if err := readBoardCards(ctx, tx, &board); err != nil {
		return domain.Board{}, err
	}
	board.Environments, err = orchestration.NewQueries(tx).Environments(ctx, scope.ID)
	return board, err
}

func readBoardCards(ctx context.Context, tx pgx.Tx, board *domain.Board) error {
	lists := make(map[string]*domain.List, len(board.Lists))
	for i := range board.Lists {
		list := &board.Lists[i]
		lists[list.ID] = list
	}
	rows, err := tx.Query(ctx, `
		SELECT c.list_id::text, c.id::text, c.branch_ref, COALESCE(c.ticket_key, ''), c.sha, c.branch_present, c.updated_at,
		       COALESCE(m.title, ''), COALESCE(m.notes, ''), w.ticket_url_template
		FROM cards c JOIN board_lists l ON l.board_id = c.board_id AND l.id = c.list_id
		JOIN workspaces w ON w.id = $2
		LEFT JOIN workspace_ticket_metadata m ON m.workspace_id=w.id AND m.ticket_key=c.ticket_key
		WHERE c.board_id = $1 AND c.archived_at IS NULL AND l.archived_at IS NULL
		ORDER BY c.list_id, c.position, c.id
	`, board.ID, board.WorkspaceID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var listID, template string
		var card domain.Card
		if err := rows.Scan(&listID, &card.ID, &card.BranchRef, &card.TicketKey, &card.SHA, &card.BranchPresent,
			&card.UpdatedAt, &card.TicketTitle, &card.Notes, &template); err != nil {
			return err
		}
		card.ExternalURL = store.TicketURL(template, card.TicketKey)
		list := lists[listID]
		list.Cards = append(list.Cards, card)
	}
	return rows.Err()
}

func readMoveScope(ctx context.Context, db orchestration.Queryer, board store.Board, cardID, destinationID string) (provider.CardMoveScope, error) {
	var card, destination pgtype.UUID
	if card.Scan(cardID) != nil || destination.Scan(destinationID) != nil {
		return provider.CardMoveScope{}, store.ErrNotFound
	}
	scope := provider.CardMoveScope{WorkspaceID: board.WorkspaceID, BoardID: board.ID}
	err := db.QueryRow(ctx, `
		SELECT card.id::text, source.id::text, destination.id::text
		FROM cards AS card
		JOIN board_lists AS source ON source.board_id = card.board_id AND source.id = card.list_id
		JOIN board_lists AS destination ON destination.board_id = card.board_id AND destination.id = $3
		WHERE card.board_id = $1 AND card.id = $2 AND card.archived_at IS NULL
		  AND source.archived_at IS NULL AND destination.archived_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM deployment_line_release_batches b
		    WHERE b.board_id = card.board_id AND b.list_id = destination.id AND (b.line_id,b.stage_id) <> ('default','uat'))
	`, board.ID, card, destination).Scan(&scope.CardID, &scope.FromListID, &scope.ToListID)
	return scope, err
}

func readTicket(ctx context.Context, tx pgx.Tx, boards []store.Board, key string) ([]ticketEntry, error) {
	entries := make([]ticketEntry, 0)
	if len(boards) == 0 {
		return entries, nil
	}
	boardIDs := make([]string, len(boards))
	for i, board := range boards {
		boardIDs[i] = board.ID
	}
	matchesByBoard, err := findTicketEntries(ctx, tx, boardIDs, key)
	if err != nil {
		return nil, err
	}
	for _, board := range boards {
		matches := matchesByBoard[board.ID]
		for i := range matches {
			matches[i].Repository = board.Repository
		}
		slices.SortFunc(matches, func(a, b ticketEntry) int { return strings.Compare(a.BranchRef, b.BranchRef) })
		entries = append(entries, matches...)
	}
	if err := readTicketProgress(ctx, tx, entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func findTicketEntries(ctx context.Context, tx pgx.Tx, boardIDs []string, key string) (map[string][]ticketEntry, error) {
	rows, err := tx.Query(ctx, `
		WITH active AS (
		    SELECT c.board_id, c.branch_ref, c.id, l.kind, l.release_key
		    FROM cards c JOIN board_lists l ON (l.board_id, l.id) = (c.board_id, c.list_id)
		    WHERE c.board_id = ANY($1::text[]::uuid[]) AND c.ticket_key = $2
		      AND c.archived_at IS NULL AND l.archived_at IS NULL
		), archived AS (
		    SELECT c.board_id, c.branch_ref, jsonb_agg(
		        jsonb_build_object('id', a.id, 'releaseKey', a.snapshot->>'releaseKey')
		        ORDER BY a.published_at DESC, a.id, c.position) AS refs
		    FROM release_archive_ticket_cards c
		    JOIN release_archives a ON (a.board_id, a.id) = (c.board_id, c.archive_id)
		    WHERE c.board_id = ANY($1::text[]::uuid[]) AND c.ticket_key = $2
		    GROUP BY c.board_id, c.branch_ref
		)
		SELECT board_id::text, branch_ref, COALESCE(active.id::text, ''), COALESCE(active.kind, ''),
		       COALESCE(active.release_key, ''), COALESCE(archived.refs, '[]'::jsonb),
		       COALESCE(m.title, ''), COALESCE(m.notes, ''), w.ticket_url_template
		FROM active FULL JOIN archived USING (board_id, branch_ref)
		JOIN boards b ON b.id=board_id
		JOIN workspaces w ON w.id=b.workspace_id
		LEFT JOIN workspace_ticket_metadata m ON m.workspace_id=w.id AND m.ticket_key=$2
	`, boardIDs, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matches := make(map[string][]ticketEntry)
	for rows.Next() {
		var template string
		entry := ticketEntry{Assignments: []ticketAssignment{}}
		if err := rows.Scan(&entry.BoardID, &entry.BranchRef, &entry.CardID, &entry.ListKind, &entry.ReleaseKey,
			&entry.Archives, &entry.Title, &entry.Notes, &template); err != nil {
			return nil, err
		}
		entry.ExternalURL = store.TicketURL(template, key)
		matches[entry.BoardID] = append(matches[entry.BoardID], entry)
	}
	return matches, rows.Err()
}

func readArchives(ctx context.Context, db orchestration.Queryer, boardID string) ([]json.RawMessage, error) {
	rows, err := db.Query(ctx, `
		SELECT snapshot FROM release_archives WHERE board_id = $1 ORDER BY published_at DESC, id
	`, boardID)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows(make([]json.RawMessage, 0), rows, pgx.RowTo[json.RawMessage])
}
