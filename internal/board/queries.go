package board

import (
	"context"
	"encoding/json"
	"errors"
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
		         'lineId', batch.line_id, 'stageId', batch.stage_id, 'releaseStageId', batch.release_stage_id) END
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
		err := row.Scan(&list.ID, &list.Kind, &list.ReleaseKey, &list.Revision, &list.ReleaseScope)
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
		SELECT c.list_id::text, c.id::text, c.branch_ref, COALESCE(c.ticket_key, ''), c.sha, c.branch_present, c.updated_at
		FROM cards c JOIN board_lists l ON l.board_id = c.board_id AND l.id = c.list_id
		WHERE c.board_id = $1 AND c.archived_at IS NULL AND l.archived_at IS NULL
		ORDER BY c.list_id, c.position, c.id
	`, board.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var listID string
		var card domain.Card
		if err := rows.Scan(&listID, &card.ID, &card.BranchRef, &card.TicketKey, &card.SHA, &card.BranchPresent, &card.UpdatedAt); err != nil {
			return err
		}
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

func readTicket(ctx context.Context, tx pgx.Tx, board store.Board, key string) ([]ticketEntry, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.id::text, c.branch_ref, l.kind, COALESCE(l.release_key, '')
		FROM cards c JOIN board_lists l ON l.board_id = c.board_id AND l.id = c.list_id
		WHERE c.board_id = $1 AND c.ticket_key = $2 AND c.archived_at IS NULL AND l.archived_at IS NULL
	`, board.ID, key)
	if err != nil {
		return nil, err
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ticketEntry, error) {
		entry := ticketEntry{BoardID: board.ID, Repository: board.Repository,
			Assignments: []ticketAssignment{}, Archives: []archiveReference{}}
		err := row.Scan(&entry.CardID, &entry.BranchRef, &entry.ListKind, &entry.ReleaseKey)
		return entry, err
	})
	if err != nil {
		return nil, err
	}
	if err := readTicketAssignments(ctx, tx, board.ID, key, entries); err != nil {
		return nil, err
	}
	runs := orchestration.NewQueries(tx)
	for i := range entries {
		entry := &entries[i]
		run, err := runs.LatestCardRun(ctx, board.ID, entry.CardID)
		switch {
		case err == nil:
			entry.setRun(entry.CardID, run)
		case errors.Is(err, pgx.ErrNoRows):
			// A new or local card may have no run yet.
		default:
			return nil, err
		}
	}
	entries, err = includeTicketArchives(ctx, tx, board, key, entries)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, func(a, b ticketEntry) int { return strings.Compare(a.BranchRef, b.BranchRef) })
	return entries, nil
}

func includeTicketArchives(ctx context.Context, tx pgx.Tx, board store.Board, key string, entries []ticketEntry) ([]ticketEntry, error) {
	byBranch := make(map[string]int, len(entries))
	for i, entry := range entries {
		byBranch[entry.BranchRef] = i
	}
	rows, err := tx.Query(ctx, `
		SELECT a.id::text, a.snapshot->>'releaseKey', card.value->>'branchRef'
		FROM release_archives a
		CROSS JOIN LATERAL jsonb_array_elements(a.snapshot->'cards') AS card(value)
		WHERE a.board_id = $1 AND card.value->>'ticketKey' = $2
		ORDER BY a.published_at DESC, a.id
	`, board.ID, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var archive archiveReference
		var branchRef string
		if err := rows.Scan(&archive.ID, &archive.ReleaseKey, &branchRef); err != nil {
			return nil, err
		}
		i, found := byBranch[branchRef]
		if !found {
			i = len(entries)
			byBranch[branchRef] = i
			entries = append(entries, ticketEntry{BoardID: board.ID, Repository: board.Repository, BranchRef: branchRef,
				Assignments: []ticketAssignment{}})
		}
		entries[i].Archives = append(entries[i].Archives, archive)
	}
	return entries, rows.Err()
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
