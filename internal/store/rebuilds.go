package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
)

// QueueRebuild 由持有 boards 列鎖的呼叫端在更新列表修訂版後，於同一交易保存重算意圖。
func QueueRebuild(ctx context.Context, tx pgx.Tx, boardID, listID string, changedAt time.Time) error {
	var kind domain.ListKind
	var revision domain.Revision
	var debounce, maxDelay int
	var automatic bool
	err := tx.QueryRow(ctx, `SELECT l.kind, l.revision, b.debounce_seconds, b.debounce_max_seconds,
		EXISTS (SELECT 1 FROM deployment_line_legacy_destinations d
			JOIN deployment_line_automatic_stages s ON (s.board_id, s.line_id, s.stage_id) = (d.board_id, d.line_id, d.stage_id)
			WHERE (d.board_id, d.list_id) = (l.board_id, l.id))
		FROM board_lists l JOIN boards b ON b.id = l.board_id
		WHERE l.board_id = $1 AND l.id = $2 AND l.archived_at IS NULL`, boardID, listID).
		Scan(&kind, &revision, &debounce, &maxDelay, &automatic)
	if err != nil {
		return notFound(err)
	}
	if kind == domain.ListLocal || !automatic {
		return nil
	}
	_, err = tx.Exec(ctx, `INSERT INTO rebuild_intents
		(board_id, list_id, target_revision, first_changed_at, last_changed_at, ready_at)
		VALUES ($1, $2, $3, $4, $4, $4::timestamptz + make_interval(secs => LEAST($5::integer, $6::integer)))
		ON CONFLICT (list_id) DO UPDATE SET
			target_revision = GREATEST(rebuild_intents.target_revision, EXCLUDED.target_revision),
			first_changed_at = LEAST(rebuild_intents.first_changed_at, EXCLUDED.first_changed_at),
			last_changed_at = GREATEST(rebuild_intents.last_changed_at, EXCLUDED.last_changed_at),
			ready_at = LEAST(
				GREATEST(rebuild_intents.last_changed_at, EXCLUDED.last_changed_at) + make_interval(secs => $5::integer),
				LEAST(rebuild_intents.first_changed_at, EXCLUDED.first_changed_at) + make_interval(secs => $6::integer)
			)`, boardID, listID, revision, changedAt, debounce, maxDelay)
	return err
}
