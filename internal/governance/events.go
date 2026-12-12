// Package governance 保存發版治理的稽核事件。
//
// 本套件只依賴 pgx，讓 store 與各業務模組都能在自己的交易內寫入。
package governance

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Action 是「類別.動作」格式的事件類型。新增類型時在此加常數，
// 並在 web/src/GovernanceEventsPage.tsx 加上顯示名稱。
type Action string

const (
	ReleaseApproved         Action = "release.approved"
	ReleasePublishRequested Action = "release.publish_requested"
	ReleasePublishResumed   Action = "release.publish_resumed"
	ReleasePublishAbandoned Action = "release.publish_abandoned"
	ReleasePriorityUpdated  Action = "release.priority_updated"

	ReleaseRollbackRequested Action = "release.rollback_requested"
	RollbackAbandoned        Action = "rollback.abandoned"
	ReleaseRollbackRetried   Action = "release.rollback_retried"

	WorkspaceSettingsUpdated   Action = "workspace.settings_updated"
	CardOrphanArchived         Action = "card.orphan_archived"
	BoardTicketKeysReextracted Action = "board.ticket_keys_reextracted"

	PolicyUpdated Action = "policy.updated"

	FreezeCreated   Action = "freeze.created"
	FreezeCancelled Action = "freeze.cancelled"

	// gitlab.* 事件含連線位置與參照名稱，查詢時只回給看板管理者。
	GitLabConnectionSaved Action = "gitlab.connection_saved"
	GitLabBoardConnected  Action = "gitlab.board_connected"
)

type Event struct {
	// BoardID 空白表示整個工作區的異動，此時須填 WorkspaceID。
	// 有 BoardID 時 WorkspaceID 可省略，由看板查得。
	WorkspaceID string
	BoardID     string
	ActorID     string
	Action      Action
	// SubjectID 是被操作的資源，例如核准、發版工作或連線。
	SubjectID string
	// Detail 只放可公開給看板成員的識別資料。不可放 token、密鑰或參照解析後的值。
	// 操作者填寫的原因放在 "reason"，畫面會單獨顯示。
	Detail map[string]any
}

// Record 在呼叫者的交易內寫入事件，與業務異動一起提交或回復。
func Record(ctx context.Context, tx pgx.Tx, event Event) error {
	detail := event.Detail
	if detail == nil {
		detail = map[string]any{}
	}
	_, err := tx.Exec(ctx, `INSERT INTO governance_events
		(workspace_id, board_id, actor_id, actor_name, action, subject_id, detail)
		VALUES (COALESCE(NULLIF($1,'')::uuid, (SELECT workspace_id FROM boards WHERE id = NULLIF($2,'')::uuid)),
			NULLIF($2,'')::uuid, $3, COALESCE((SELECT display_name FROM users WHERE id::text = $3), ''), $4, $5, $6)`,
		event.WorkspaceID, event.BoardID, event.ActorID, string(event.Action), event.SubjectID, detail)
	if err != nil {
		return fmt.Errorf("record governance event %s: %w", event.Action, err)
	}
	return nil
}

type Entry struct {
	ID        string         `json:"id"`
	At        time.Time      `json:"at"`
	ActorID   string         `json:"actorId"`
	ActorName string         `json:"actorName"`
	Action    Action         `json:"action"`
	SubjectID string         `json:"subjectId"`
	Detail    map[string]any `json:"detail"`
	// WorkspaceWide 標示不屬於單一看板的工作區異動。
	WorkspaceWide bool `json:"workspaceWide,omitempty"`
}

// Position 指向上一頁最後一筆事件。
type Position struct {
	At time.Time
	ID string
}

type Query struct {
	WorkspaceID, BoardID string
	// IncludeConnections 允許回傳 gitlab.* 事件。
	IncludeConnections bool
	After              *Position
	Limit              int
}

type Querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// List 回傳看板事件與所屬工作區的全區事件，新到舊。
func List(ctx context.Context, db Querier, query Query) ([]Entry, error) {
	var afterAt *time.Time
	var afterID *string
	if query.After != nil {
		afterAt, afterID = &query.After.At, &query.After.ID
	}
	const columns = `SELECT id, at, actor_id, actor_name, action, subject_id, detail, board_id IS NULL AS workspace_wide
		FROM governance_events`
	const page = ` AND ($3 OR action NOT LIKE 'gitlab.%')
		AND ($4::timestamptz IS NULL OR (at, id) < ($4, $5::uuid))
		ORDER BY at DESC, id DESC LIMIT $6`
	rows, err := db.Query(ctx, `SELECT * FROM (
		(`+columns+` WHERE board_id = $1`+page+`)
		UNION ALL
		(`+columns+` WHERE board_id IS NULL AND workspace_id = $2`+page+`)
	) events ORDER BY at DESC, id DESC LIMIT $6`,
		query.BoardID, query.WorkspaceID, query.IncludeConnections, afterAt, afterID, query.Limit)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows(make([]Entry, 0, query.Limit), rows, func(row pgx.CollectableRow) (Entry, error) {
		var entry Entry
		err := row.Scan(&entry.ID, &entry.At, &entry.ActorID, &entry.ActorName, &entry.Action,
			&entry.SubjectID, &entry.Detail, &entry.WorkspaceWide)
		entry.At = entry.At.UTC()
		return entry, err
	})
}
