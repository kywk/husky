package gitlab

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"husky/internal/domain"
	"husky/internal/provider"
)

const branchPrefix = "refs/heads/"

var _ provider.Repository = (*Client)(nil)

func (c *Client) GetRepository(ctx context.Context, repo domain.RepositoryID) (domain.Repository, error) {
	p, err := c.project(ctx, repo)
	if err != nil {
		return domain.Repository{}, err
	}
	var result struct {
		ID   int64
		Path string `json:"path_with_namespace"`
	}
	if _, err := p.request(ctx, http.MethodGet, "", nil, nil, &result); err != nil {
		return domain.Repository{}, err
	}
	if strconv.FormatInt(result.ID, 10) != p.id || result.Path == "" {
		return domain.Repository{}, errors.New("GitLab project response does not match repository")
	}
	return domain.Repository{RepositoryID: repo, Path: result.Path}, nil
}

type gitLabRef struct {
	Name   string
	Commit struct{ ID string }
}

func (c *Client) ListBranches(ctx context.Context, repo domain.RepositoryID, cursor string) (provider.BranchPage, error) {
	number := 1
	if cursor != "" {
		var err error
		number, err = strconv.Atoi(cursor)
		if err != nil || number < 2 {
			return provider.BranchPage{}, errors.New("invalid GitLab branch cursor")
		}
	}
	p, err := c.project(ctx, repo)
	if err != nil {
		return provider.BranchPage{}, err
	}
	items, next, err := getPage[gitLabRef](ctx, p, "/repository/branches", url.Values{}, number)
	if err != nil {
		return provider.BranchPage{}, err
	}
	result := provider.BranchPage{Branches: make([]provider.Branch, 0, len(items))}
	for _, item := range items {
		if !validRefName(item.Name) || !validSHA(item.Commit.ID) {
			return provider.BranchPage{}, errors.New("invalid GitLab branch in list response")
		}
		result.Branches = append(result.Branches, provider.Branch{Ref: branchPrefix + item.Name, SHA: strings.ToLower(item.Commit.ID)})
	}
	if next != 0 {
		result.NextCursor = strconv.Itoa(next)
	}
	return result, nil
}

func (c *Client) LookupRef(ctx context.Context, repo domain.RepositoryID, ref string) (string, bool, error) {
	p, err := c.project(ctx, repo)
	if err != nil {
		return "", false, err
	}
	return p.lookupRef(ctx, ref)
}

func (p project) lookupRef(ctx context.Context, ref string) (string, bool, error) {
	var resource, kind string
	name, isBranch := strings.CutPrefix(ref, branchPrefix)
	if isBranch {
		resource, kind = "branches", "Branch"
	} else if tag, ok := strings.CutPrefix(ref, "refs/tags/"); ok {
		name, resource, kind = tag, "tags", "Tag"
	}
	if resource == "" || !validRefName(name) {
		return "", false, errors.New("invalid GitLab branch or tag ref")
	}
	var item gitLabRef
	_, err := p.request(ctx, http.MethodGet, "/repository/"+resource+"/"+url.PathEscape(name), nil, nil, &item)
	if err != nil {
		var failure *apiError
		if errors.As(err, &failure) && failure.status == http.StatusNotFound && failure.message == "404 "+kind+" Not Found" {
			return "", false, nil
		}
		return "", false, err
	}
	if item.Name != name || !validSHA(item.Commit.ID) {
		return "", false, errors.New("GitLab ref response does not match requested ref")
	}
	return strings.ToLower(item.Commit.ID), true, nil
}

func IsManagedBranch(ref string) bool {
	return strings.HasPrefix(ref, branchPrefix+"husky/") || strings.HasPrefix(ref, branchPrefix+"preview/")
}

func validRefName(name string) bool {
	if name == "" || name == "@" || len(name) > 1024 || strings.HasSuffix(name, ".") || strings.Contains(name, "..") || strings.Contains(name, "@{") {
		return false
	}
	for _, element := range strings.Split(name, "/") {
		if element == "" || strings.HasPrefix(element, ".") || strings.HasSuffix(element, ".lock") {
			return false
		}
	}
	return strings.IndexFunc(name, func(r rune) bool {
		return r <= ' ' || r == 0x7f || strings.ContainsRune(`~^:?*[\`, r)
	}) == -1
}

func validSHA(sha string) bool {
	if len(sha) != 40 && len(sha) != 64 || strings.Trim(sha, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(sha)
	return err == nil
}
