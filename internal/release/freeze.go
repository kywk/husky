package release

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/governance"
)

// frozenError 阻擋凍結期內的新發版工作；續作既有工作不檢查。
type frozenError struct{ freeze governance.Freeze }

func (e *frozenError) Error() string {
	return "目前在發版凍結期，無法建立新的發版工作。解除時間 " + e.freeze.EndsAt.Format(time.RFC3339) + "；原因：" + e.freeze.Reason
}

func (e *frozenError) response() any {
	return map[string]any{"code": "release_frozen", "message": e.Error(), "details": map[string]any{
		"freezeId": e.freeze.ID, "endsAt": e.freeze.EndsAt, "reason": e.freeze.Reason,
	}}
}

func checkFreeze(ctx context.Context, tx pgx.Tx, boardID string) error {
	freeze, err := governance.ActiveFreeze(ctx, tx, boardID)
	if err != nil || freeze == nil {
		return err
	}
	return &frozenError{*freeze}
}
