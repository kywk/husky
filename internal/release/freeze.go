package release

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/governance"
	"husky/internal/message"
)

// frozenError 阻擋凍結期內的新發版工作；續作既有工作不檢查。
type frozenError struct{ freeze governance.Freeze }

func (e *frozenError) Error() string {
	return e.message().Reason
}

func (e *frozenError) message() message.Message {
	return message.ReleaseFrozen.With("endsAt", e.freeze.EndsAt.Format(time.RFC3339)).With("reason", e.freeze.Reason)
}

func (e *frozenError) response() any {
	return map[string]any{"code": "release_frozen", "message": e.Error(), "params": e.message().ReasonParams, "details": map[string]any{
		"freezeId": e.freeze.ID, "endsAt": e.freeze.EndsAt, "reason": e.freeze.Reason,
	}}
}

// checkFreeze 在凍結期內只放行附理由的 hotfix 批次，回傳要固定在候選上的覆寫紀錄。
// 不在凍結期時忽略覆寫要求。
func checkFreeze(ctx context.Context, tx pgx.Tx, boardID, listID string, request *FreezeOverrideRequest) (*FreezeOverride, error) {
	freeze, err := governance.ActiveFreeze(ctx, tx, boardID)
	if err != nil || freeze == nil {
		return nil, err
	}
	if request == nil {
		return nil, &frozenError{*freeze}
	}
	var hotfix bool
	if err := tx.QueryRow(ctx, `SELECT priority='hotfix' FROM board_lists WHERE id=$1 AND board_id=$2`, listID, boardID).Scan(&hotfix); err != nil {
		return nil, err
	}
	if !hotfix {
		return nil, &frozenError{*freeze}
	}
	return &FreezeOverride{FreezeID: freeze.ID, Reason: request.Reason}, nil
}

// secondApproverError 依雙人規則的來源回報原因。
func secondApproverError(override *FreezeOverride) error {
	if override != nil {
		return errOverrideSecondApprover
	}
	return errSecondApprover
}
