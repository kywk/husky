// Package controlcenter provides workspace-scoped deployment and ticket matrices.
package controlcenter

import (
	"time"

	"husky/internal/domain"
	"husky/internal/message"
)

type TicketRef struct {
	TicketKey string `json:"ticketKey"`
	domain.TicketFields
}

type Column struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Kind        string `json:"kind"`
	Role        string `json:"role,omitempty"`
	Environment string `json:"environment,omitempty"`
	BoardID     string `json:"boardId,omitempty"`
	TargetID    string `json:"targetId,omitempty"`
}

type Version struct {
	RunID        string          `json:"runId"`
	CandidateID  string          `json:"candidateId"`
	OperationID  string          `json:"operationId"`
	SHA          string          `json:"sha"`
	ArtifactID   string          `json:"artifactId"`
	Pipeline     domain.Pipeline `json:"pipeline"`
	DeploymentID string          `json:"deploymentId"`
	DeployedAt   time.Time       `json:"deployedAt"`
}

type Failure struct {
	RunID       string                  `json:"runId"`
	OperationID string                  `json:"operationId"`
	Status      domain.DeploymentStatus `json:"status"`
	At          time.Time               `json:"at"`
	message.Message
}

type Target struct {
	TargetID string `json:"targetId"`
	Name     string `json:"name"`
	// NameCode 只在 Name 是 Husky 的固定名稱時提供。
	NameCode       string                  `json:"nameCode,omitempty"`
	Environment    string                  `json:"environment"`
	State          domain.EnvironmentState `json:"state"`
	Current        *Version                `json:"current"`
	LastSuccessful *Version                `json:"lastSuccessful"`
	LatestFailure  *Failure                `json:"latestFailure,omitempty"`
}

type Cell struct {
	ColumnID     string      `json:"columnId"`
	Coverage     string      `json:"coverage"`
	TotalTickets *int        `json:"totalTickets"`
	Preview      []TicketRef `json:"preview"`
	Targets      []Target    `json:"targets"`
}

type Service struct {
	BoardID    string            `json:"boardId"`
	Name       string            `json:"name"`
	Repository domain.Repository `json:"repository"`
}

type OverviewRow struct {
	Service
	Cells []Cell `json:"cells"`
}

type Warning struct {
	domain.TicketFields
	Kind        string `json:"kind"`
	BoardID     string `json:"boardId"`
	CardID      string `json:"cardId"`
	BranchRef   string `json:"branchRef"`
	TicketKey   string `json:"ticketKey,omitempty"`
	RunID       string `json:"runId"`
	StepOrdinal int    `json:"stepOrdinal"`
	TargetID    string `json:"targetId,omitempty"`
	LineID      string `json:"lineId,omitempty"`
	StageID     string `json:"stageId,omitempty"`
}

type Overview struct {
	Snapshot
	Totals   Totals        `json:"totals"`
	Rows     []OverviewRow `json:"rows"`
	Warnings []Warning     `json:"warnings"`
}

type Totals struct {
	Boards  int `json:"boards"`
	Tickets int `json:"tickets"`
}

type Snapshot struct {
	WorkspaceID string    `json:"workspaceId"`
	SnapshotID  string    `json:"snapshotId"`
	AsOf        time.Time `json:"asOf"`
	ExpiresAt   time.Time `json:"expiresAt"`
	Columns     []Column  `json:"columns"`
}

type TicketPage struct {
	Snapshot
	TotalTickets int         `json:"totalTickets"`
	Items        []TicketRow `json:"items"`
	NextCursor   string      `json:"nextCursor,omitempty"`
}

type CellPage struct {
	WorkspaceID  string      `json:"workspaceId"`
	BoardID      string      `json:"boardId"`
	ColumnID     string      `json:"columnId"`
	TargetID     string      `json:"targetId,omitempty"`
	SnapshotID   string      `json:"snapshotId"`
	TotalTickets int         `json:"totalTickets"`
	Items        []TicketRef `json:"items"`
	NextCursor   string      `json:"nextCursor,omitempty"`
}

type TicketRow struct {
	TicketRef
	Different bool              `json:"different"`
	Services  []ServiceProgress `json:"services"`
}

type ServiceProgress struct {
	Service
	Branches []BranchProgress `json:"branches"`
}

type BranchProgress struct {
	CardID    string     `json:"cardId,omitempty"`
	BranchRef string     `json:"branchRef"`
	State     string     `json:"state"`
	Positions []Position `json:"positions"`
}

type Position struct {
	ColumnID string   `json:"columnId"`
	TargetID string   `json:"targetId,omitempty"`
	LineID   string   `json:"lineId,omitempty"`
	StageID  string   `json:"stageId,omitempty"`
	Version  *Version `json:"version,omitempty"`
}
