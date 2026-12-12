package domain

import "time"

// RepositoryID 識別 Git 平台上的 repo。Instance 是平台實例的固定識別，
// 同一實例的多組連線或憑證須使用同一個 Instance。
type RepositoryID struct {
	Provider  string `json:"provider"`
	Instance  string `json:"instance"`
	ProjectID string `json:"projectId"`
}

type Repository struct {
	RepositoryID
	Path string `json:"path"`
}

type Revision int64

type ListKind string

const (
	ListLocal   ListKind = "local"
	ListDEV     ListKind = "dev"
	ListSIT     ListKind = "sit"
	ListRelease ListKind = "release"
)

type Card struct {
	TicketTitle   string    `json:"ticketTitle"`
	Notes         string    `json:"notes"`
	ExternalURL   string    `json:"externalUrl"`
	ID            string    `json:"id"`
	BranchRef     string    `json:"branchRef"`
	TicketKey     string    `json:"ticketKey,omitempty"`
	SHA           string    `json:"sha"`
	BranchPresent bool      `json:"branchPresent"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type ReleaseScope struct {
	LineID         string `json:"lineId"`
	StageID        string `json:"stageId"`
	ReleaseStageID string `json:"releaseStageId"`
}

// List.Revision 辨識該列表的期望組版內容，順序、成員、來源 SHA 或分支存在狀態變動時遞增。
type List struct {
	ID           string        `json:"id"`
	Kind         ListKind      `json:"kind"`
	ReleaseKey   string        `json:"releaseKey,omitempty"`
	Revision     Revision      `json:"revision"`
	Cards        []Card        `json:"cards"`
	ReleaseScope *ReleaseScope `json:"releaseScope,omitempty"`
	// Priority 只有 release 批次標為 hotfix 時回傳。
	Priority ReleasePriority `json:"priority,omitempty"`
}

// ReleasePriority 只影響部署佇列順序與凍結期覆寫資格。
type ReleasePriority string

const (
	PriorityNormal ReleasePriority = "normal"
	PriorityHotfix ReleasePriority = "hotfix"
)

// Board.Revision 用於列表及卡片位置的樂觀鎖。Lists 與各列表的 Cards 依畫面順序排列。
type Board struct {
	ID           string                            `json:"id"`
	WorkspaceID  string                            `json:"workspaceId"`
	Repository   Repository                        `json:"repository"`
	Revision     Revision                          `json:"revision"`
	Lists        []List                            `json:"lists"`
	Environments map[Environment]EnvironmentStatus `json:"environments"`
}

// MoveCard 在同一交易內比較看板修訂版、移卡並更新受影響的列表修訂版。
// BeforeCardID 指向目的列表中的相鄰卡片，省略時放在該列表末尾。
type MoveCard struct {
	ExpectedRevision  Revision `json:"expectedRevision"`
	DestinationListID string   `json:"destinationListId"`
	BeforeCardID      string   `json:"beforeCardId,omitempty"`
}

type TicketFields struct {
	Title       string `json:"title"`
	Notes       string `json:"notes"`
	ExternalURL string `json:"externalUrl"`
}
