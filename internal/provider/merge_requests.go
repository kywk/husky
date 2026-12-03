package provider

import (
	"context"
	"errors"
	"time"

	"husky/internal/domain"
)

var ErrMergeRequestAccessDenied = errors.New("merge request access denied")

type MergeRequestBranch struct {
	Repository domain.Repository `json:"repository"`
	BranchRef  string            `json:"branchRef"`
}

type MergeRequest struct {
	Provider  string             `json:"provider"`
	ID        string             `json:"id"`
	IID       string             `json:"iid"`
	Title     string             `json:"title"`
	State     string             `json:"state"`
	URL       string             `json:"url"`
	Source    MergeRequestBranch `json:"source"`
	Target    MergeRequestBranch `json:"target"`
	UpdatedAt time.Time          `json:"updatedAt"`
}

// IncomingMergeRequests uses the target repository's connection for the list and for
// checking access on later pages. A provider may resolve sources on other repositories.
type IncomingMergeRequests interface {
	ListIncomingMergeRequests(context.Context, domain.Repository, string) ([]MergeRequest, error)
	CheckIncomingMergeRequestAccess(context.Context, domain.Repository, string, []domain.RepositoryID) error
}
