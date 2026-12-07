package governance

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// RollbackHold 表示正式環境落後 main：下一次發版須確認處理方式並重新核准。
type RollbackHold struct {
	ID                string `json:"id"`
	RollbackID        string `json:"rollbackId"`
	ArchiveID         string `json:"archiveId"`
	ReleaseKey        string `json:"releaseKey"`
	TargetEnvironment string `json:"targetEnvironment"`
	SHA               string `json:"sha"`
	ArtifactID        string `json:"artifactId"`
	// RollbackStatus 為 failed 時，正式環境實際版本需另行核對。
	RollbackStatus string    `json:"rollbackStatus"`
	RequestReason  string    `json:"requestReason"`
	CreatedAt      time.Time `json:"createdAt"`
}

// HoldApplies 判斷未解除的保留 h 是否適用於正式目標 $2；$1 為看板 ID。
// 目標已從看板設定移除時一律適用，避免改名後靜默略過保留。
const HoldApplies = `h.board_id = $1 AND h.released_at IS NULL AND (h.target_environment = $2 OR NOT EXISTS (
	SELECT 1 FROM control_center_configured_targets t
	 WHERE t.board_id = h.board_id AND t.production AND t.target_environment = h.target_environment))`

// ActiveRollbackHolds 回傳看板未解除的退版保留，新到舊。
func ActiveRollbackHolds(ctx context.Context, db Querier, boardID string) ([]RollbackHold, error) {
	rows, err := db.Query(ctx, `SELECT h.id, h.rollback_id, r.archive_id, a.snapshot->>'releaseKey', h.target_environment,
		       r.sha, r.artifact_id, r.status, r.request_reason, h.created_at
		  FROM release_rollback_holds h
		  JOIN release_rollbacks r ON r.id = h.rollback_id
		  JOIN release_archives a ON a.id = r.archive_id
		 WHERE h.board_id = $1 AND h.released_at IS NULL
		 ORDER BY h.created_at DESC, h.id`, boardID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (RollbackHold, error) {
		var hold RollbackHold
		err := row.Scan(&hold.ID, &hold.RollbackID, &hold.ArchiveID, &hold.ReleaseKey, &hold.TargetEnvironment,
			&hold.SHA, &hold.ArtifactID, &hold.RollbackStatus, &hold.RequestReason, &hold.CreatedAt)
		hold.CreatedAt = hold.CreatedAt.UTC()
		return hold, err
	})
}
