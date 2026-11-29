// Package templates manages immutable workspace deployment templates and their application to boards.
package templates

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"husky/internal/domain"
	"husky/internal/lines"
	"husky/internal/store"
)

type Configuration struct {
	BaseBranch          string `json:"baseBranch"`
	TicketBranchPattern string `json:"ticketBranchPattern"`
	lines.Topology
}

type Draft struct {
	Name string `json:"name"`
	Configuration
}

type Version struct {
	TemplateID  string `json:"templateId"`
	WorkspaceID string `json:"workspaceId"`
	Version     int64  `json:"version"`
	Draft
	CreatedBy string    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}

type catalog struct {
	DefaultTemplateID *string   `json:"defaultTemplateId"`
	Templates         []Version `json:"templates"`
}

type updateRequest struct {
	ExpectedVersion int64 `json:"expectedVersion"`
	Draft
}

type applyRequest struct {
	TemplateID       string          `json:"templateId"`
	Version          int64           `json:"version"`
	ExpectedRevision domain.Revision `json:"expectedRevision"`
}

type boardState struct {
	BoardID        string          `json:"boardId"`
	Revision       domain.Revision `json:"revision"`
	ConfigRevision domain.Revision `json:"configRevision"`
	Source         *boardSource    `json:"source,omitempty"`
}

type boardSource struct {
	TemplateID     string          `json:"templateId"`
	Version        int64           `json:"version"`
	Name           string          `json:"name"`
	ConfigRevision domain.Revision `json:"configRevision"`
	AppliedBy      string          `json:"appliedBy"`
	AppliedAt      time.Time       `json:"appliedAt"`
}

type versionConflict struct{ CurrentVersion int64 }

func (versionConflict) Error() string { return "deployment template version conflict" }

func (draft *Draft) validate() error {
	draft.Name = strings.TrimSpace(draft.Name)
	if draft.Name == "" || utf8.RuneCountInString(draft.Name) > 200 || strings.ContainsRune(draft.Name, 0) {
		return invalid("name must be 1 to 200 characters")
	}
	return draft.Configuration.validate()
}

func (config Configuration) validate() error {
	if err := store.ValidateRepositoryBranches(config.BaseBranch, config.TicketBranchPattern); err != nil {
		return err
	}
	if err := lines.ValidateTopology(config.Topology); err != nil {
		return err
	}
	return lines.ValidateSuccessBranches(config.Topology, config.BaseBranch, config.TicketBranchPattern)
}

func invalid(message string) error { return fmt.Errorf("%w: %s", store.ErrInvalid, message) }
