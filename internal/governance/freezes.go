package governance

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Freeze 是一段發版凍結期。BoardID 空白表示整個工作區。
type Freeze struct {
	ID           string     `json:"id"`
	BoardID      string     `json:"boardId,omitempty"`
	StartsAt     time.Time  `json:"startsAt"`
	EndsAt       time.Time  `json:"endsAt"`
	Reason       string     `json:"reason"`
	CreatedBy    string     `json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
	CancelledAt  *time.Time `json:"cancelledAt,omitempty"`
	CancelledBy  string     `json:"cancelledBy,omitempty"`
	CancelReason string     `json:"cancelReason,omitempty"`
}

// FreezeFields 是 ScanFreeze 依序讀取的 release_freezes 欄位。
const FreezeFields = `id, COALESCE(board_id::text,''), starts_at, ends_at, reason, created_by, created_at,
	cancelled_at, COALESCE(cancelled_by,''), COALESCE(cancel_reason,'')`

func ScanFreeze(row pgx.Row) (Freeze, error) {
	var freeze Freeze
	err := row.Scan(&freeze.ID, &freeze.BoardID, &freeze.StartsAt, &freeze.EndsAt, &freeze.Reason,
		&freeze.CreatedBy, &freeze.CreatedAt, &freeze.CancelledAt, &freeze.CancelledBy, &freeze.CancelReason)
	freeze.StartsAt, freeze.EndsAt, freeze.CreatedAt = freeze.StartsAt.UTC(), freeze.EndsAt.UTC(), freeze.CreatedAt.UTC()
	if freeze.CancelledAt != nil {
		*freeze.CancelledAt = freeze.CancelledAt.UTC()
	}
	return freeze, err
}

type RowQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// ActiveFreeze 回傳目前套用於看板的凍結期，沒有時為 nil。
// 同時有多段時取最晚結束者，其結束時間即解除時間。
func ActiveFreeze(ctx context.Context, db RowQuerier, boardID string) (*Freeze, error) {
	// 用 clock_timestamp：呼叫者的交易可能在等看板列鎖時跨過開始時間。
	freeze, err := ScanFreeze(db.QueryRow(ctx, `SELECT `+FreezeFields+` FROM release_freezes
		WHERE workspace_id=(SELECT workspace_id FROM boards WHERE id=$1) AND (board_id IS NULL OR board_id=$1)
			AND cancelled_at IS NULL AND starts_at <= clock_timestamp() AND ends_at > clock_timestamp()
		ORDER BY ends_at DESC, id LIMIT 1`, boardID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &freeze, nil
}
