package release

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/governance"
	"husky/internal/message"
)

var errApprovalPredatesRollback = newProblem(message.ApprovalPredatesRollback)

// heldError 要求發版者以保留 ID 與處理說明確認退版保留。
type heldError struct{ holdID string }

func (e *heldError) Error() string {
	return message.RollbackAcknowledgement.Reason
}

func (e *heldError) response() any {
	return map[string]any{"code": "rollback_acknowledgement_required", "message": e.Error(),
		"details": map[string]any{"holdId": e.holdID}}
}

// checkRollbackHold 檢查本批正式目標的退版保留，回傳保留建立時間與要固定於快照的確認內容。
func checkRollbackHold(ctx context.Context, tx pgx.Tx, boardID string, list releaseList,
	acknowledgement *RollbackAcknowledgement) (*time.Time, *RollbackAcknowledgement, error) {
	var production string
	if list.binding != nil {
		production = list.binding.ProductionEnvironment
	}
	if production == "" {
		if err := tx.QueryRow(ctx, `SELECT production_environment FROM boards WHERE id=$1`, boardID).Scan(&production); err != nil {
			return nil, nil, err
		}
	}
	if production == "" {
		return nil, nil, nil
	}
	var id string
	var createdAt time.Time
	err := tx.QueryRow(ctx, `SELECT h.id::text, h.created_at FROM release_rollback_holds h
		WHERE `+governance.HoldApplies+` ORDER BY h.created_at DESC, h.id LIMIT 1`, boardID, production).Scan(&id, &createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if acknowledgement == nil || acknowledgement.HoldID != id {
		return nil, nil, &heldError{holdID: id}
	}
	return &createdAt, acknowledgement, nil
}

// releaseRollbackHold 解除此正式派送目標上的退版保留。
func releaseRollbackHold(ctx context.Context, tx pgx.Tx, boardID, operationID string) error {
	var target string
	if err := tx.QueryRow(ctx, `SELECT target_environment FROM orchestration_dispatches
		WHERE board_id=$1 AND operation_id=$2`, boardID, operationID).Scan(&target); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE release_rollback_holds h SET released_at=clock_timestamp()
		WHERE `+governance.HoldApplies, boardID, target)
	return err
}
