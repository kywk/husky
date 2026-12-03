package gitlab

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
)

var _ provider.IncomingMergeRequests = (*Client)(nil)

type mergeRequestResponse struct {
	ID              int64     `json:"id"`
	IID             int64     `json:"iid"`
	Title           string    `json:"title"`
	State           string    `json:"state"`
	WebURL          string    `json:"web_url"`
	SourceProjectID int64     `json:"source_project_id"`
	TargetProjectID int64     `json:"target_project_id"`
	SourceBranch    string    `json:"source_branch"`
	TargetBranch    string    `json:"target_branch"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (c *Client) ListIncomingMergeRequests(ctx context.Context, target domain.Repository, ref string) ([]provider.MergeRequest, error) {
	p, query, err := c.incomingMergeRequestProject(ctx, target, ref)
	if err != nil {
		return nil, err
	}
	branch := query.Get("target_branch")
	sources := map[string]domain.Repository{target.ProjectID: target}
	items := make([]provider.MergeRequest, 0)
	for page := 1; page != 0; {
		rows, next, err := getPage[mergeRequestResponse](ctx, p, "/merge_requests", query, page)
		if err != nil {
			return nil, mergeRequestAccessError(err)
		}
		for _, row := range rows {
			if strconv.FormatInt(row.TargetProjectID, 10) != target.ProjectID || row.TargetBranch != branch || row.SourceProjectID <= 0 {
				continue
			}
			if row.ID <= 0 || row.IID <= 0 || !validRefName(row.SourceBranch) || row.UpdatedAt.IsZero() {
				return nil, errors.New("invalid incoming GitLab merge request")
			}
			sourceID := strconv.FormatInt(row.SourceProjectID, 10)
			source, checked := sources[sourceID]
			if !checked {
				source, err = p.mergeRequestSource(ctx, target.RepositoryID, sourceID)
				if status := mergeRequestHTTPStatus(err); err != nil && status != http.StatusForbidden && status != http.StatusNotFound {
					return nil, mergeRequestAccessError(err)
				}
				sources[sourceID] = source
			}
			if source.ProjectID == "" {
				continue
			}
			items = append(items, provider.MergeRequest{
				Provider: target.Provider, ID: strconv.FormatInt(row.ID, 10), IID: strconv.FormatInt(row.IID, 10),
				Title: row.Title, State: row.State, URL: mergeRequestURL(row.WebURL), UpdatedAt: row.UpdatedAt.UTC(),
				Source: provider.MergeRequestBranch{Repository: source, BranchRef: branchPrefix + row.SourceBranch},
				Target: provider.MergeRequestBranch{Repository: target, BranchRef: ref},
			})
		}
		page = next
	}
	return items, nil
}

func (c *Client) CheckIncomingMergeRequestAccess(ctx context.Context, target domain.Repository, ref string, sources []domain.RepositoryID) error {
	p, query, err := c.incomingMergeRequestProject(ctx, target, ref)
	if err != nil {
		return err
	}
	query.Set("per_page", "1")
	var rows []mergeRequestResponse
	if _, err := p.request(ctx, http.MethodGet, "/merge_requests", query, nil, &rows); err != nil {
		return mergeRequestAccessError(err)
	}
	if rows == nil {
		return errors.New("GitLab merge request list did not contain an array")
	}
	for _, source := range sources {
		if source == target.RepositoryID {
			continue
		}
		if source.Provider != target.Provider || source.Instance != target.Instance || !positiveID(source.ProjectID) {
			return errors.New("invalid incoming GitLab merge request source")
		}
		if _, err := p.mergeRequestSource(ctx, target.RepositoryID, source.ProjectID); err != nil {
			return mergeRequestAccessError(err)
		}
	}
	return nil
}

func (c *Client) incomingMergeRequestProject(ctx context.Context, target domain.Repository, ref string) (project, url.Values, error) {
	branch, ok := strings.CutPrefix(ref, branchPrefix)
	if !ok || !validRefName(branch) {
		return project{}, nil, errors.New("invalid incoming GitLab merge request target ref")
	}
	p, err := c.project(ctx, target.RepositoryID)
	return p, url.Values{"scope": {"all"}, "state": {"all"}, "target_branch": {branch}, "order_by": {"updated_at"}, "sort": {"desc"}}, err
}

func (p project) mergeRequestSource(ctx context.Context, target domain.RepositoryID, sourceID string) (domain.Repository, error) {
	p.api = strings.TrimSuffix(p.api, "/"+p.id) + "/" + sourceID
	var result projectResponse
	if _, err := p.request(ctx, http.MethodGet, "", nil, nil, &result); err != nil {
		return domain.Repository{}, err
	}
	if strconv.FormatInt(result.ID, 10) != sourceID || result.Path == "" {
		return domain.Repository{}, errors.New("GitLab source project response did not match the merge request")
	}
	target.ProjectID = sourceID
	return domain.Repository{RepositoryID: target, Path: result.Path}, nil
}

func mergeRequestHTTPStatus(err error) int {
	var failure *apiError
	if errors.As(err, &failure) {
		return failure.status
	}
	return 0
}

func mergeRequestAccessError(err error) error {
	switch mergeRequestHTTPStatus(err) {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return provider.ErrMergeRequestAccessDenied
	default:
		return err
	}
}

func mergeRequestURL(webURL string) string {
	link, err := url.Parse(webURL)
	if err != nil || (link.Scheme != "https" && link.Scheme != "http") || link.Hostname() == "" || link.User != nil {
		return ""
	}
	return link.String()
}
