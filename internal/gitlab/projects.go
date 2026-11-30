package gitlab

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

var (
	ErrProjectCursor       = errors.New("invalid GitLab project cursor")
	ErrProjectOutsideGroup = errors.New("GitLab project is outside the configured group")
)

type ProjectScope struct {
	BaseURL          string
	AccessToken      string
	GroupIdentifier  string
	IncludeSubgroups bool
}

type Project struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Path          string `json:"path_with_namespace"`
	DefaultBranch string `json:"default_branch"`
	Visibility    string `json:"visibility"`
	Archived      bool   `json:"archived"`
}

func (p Project) ProjectID() string { return strconv.FormatInt(p.ID, 10) }

func (c *Client) instance(scope ProjectScope) project {
	return project{
		http: c.http, api: strings.TrimRight(scope.BaseURL, "/") + "/api/v4",
		connection: Connection{AccessToken: scope.AccessToken},
	}
}

// ListProjects uses the group's offset pagination or the instance's ID keyset pagination.
func (c *Client) ListProjects(ctx context.Context, scope ProjectScope, search, cursor string) ([]Project, string, error) {
	p := c.instance(scope)
	query := url.Values{"order_by": {"id"}, "sort": {"asc"}}
	if search != "" {
		query.Set("search", search)
	}
	var items []Project
	var next string
	if scope.GroupIdentifier != "" {
		page := 1
		if cursor != "" {
			var err error
			page, err = strconv.Atoi(cursor)
			if err != nil || !positiveID(cursor) || page < 2 {
				return nil, "", ErrProjectCursor
			}
		}
		query.Set("include_subgroups", strconv.FormatBool(scope.IncludeSubgroups))
		query.Set("with_shared", "false")
		var nextPage int
		var err error
		items, nextPage, err = getPage[Project](ctx, p, "/groups/"+url.PathEscape(scope.GroupIdentifier)+"/projects", query, page)
		if err != nil {
			return nil, "", err
		}
		if nextPage != 0 {
			next = strconv.Itoa(nextPage)
		}
	} else {
		query.Set("pagination", "keyset")
		query.Set("per_page", strconv.Itoa(pageSize))
		if cursor != "" {
			if !positiveID(cursor) {
				return nil, "", ErrProjectCursor
			}
			query.Set("id_after", cursor)
		}
		headers, err := p.request(ctx, http.MethodGet, "/projects", query, nil, &items)
		if err != nil {
			return nil, "", err
		}
		next, err = nextProjectKey(headers, cursor)
		if err != nil {
			return nil, "", err
		}
	}
	if items == nil {
		return nil, "", errors.New("GitLab project list did not contain an array")
	}
	for _, item := range items {
		if item.ID <= 0 || item.Path == "" {
			return nil, "", errors.New("GitLab project list returned an invalid project")
		}
	}
	return items, next, nil
}

func nextProjectKey(headers http.Header, current string) (string, error) {
	for _, field := range headers.Values("Link") {
		for _, link := range strings.Split(field, ",") {
			if !strings.Contains(link, `rel="next"`) {
				continue
			}
			start, end := strings.IndexByte(link, '<'), strings.IndexByte(link, '>')
			if start < 0 || end <= start+1 {
				return "", errors.New("invalid GitLab project pagination link")
			}
			continuation, err := url.Parse(link[start+1 : end])
			if err != nil {
				return "", errors.New("invalid GitLab project pagination link")
			}
			// Use the continuation value and rebuild the request on the configured instance.
			next := continuation.Query().Get("id_after")
			after, _ := strconv.ParseInt(current, 10, 64)
			id, _ := strconv.ParseInt(next, 10, 64)
			if !positiveID(next) || id <= after {
				return "", errors.New("invalid GitLab project pagination key")
			}
			return next, nil
		}
	}
	return "", nil
}

// ProjectInScope rechecks visibility and group ownership when the board is created.
func (c *Client) ProjectInScope(ctx context.Context, scope ProjectScope, id string) (Project, error) {
	if !positiveID(id) {
		return Project{}, errors.New("invalid GitLab project ID")
	}
	p := c.instance(scope)
	var item Project
	if _, err := p.request(ctx, http.MethodGet, "/projects/"+id, nil, nil, &item); err != nil {
		return Project{}, err
	}
	split := strings.LastIndexByte(item.Path, '/')
	if item.ProjectID() != id || split <= 0 || split == len(item.Path)-1 {
		return Project{}, errors.New("GitLab project response did not match the requested project")
	}
	if scope.GroupIdentifier == "" {
		return item, nil
	}
	var group struct {
		Path string `json:"full_path"`
	}
	query := url.Values{"with_projects": {"false"}}
	if _, err := p.request(ctx, http.MethodGet, "/groups/"+url.PathEscape(scope.GroupIdentifier), query, nil, &group); err != nil {
		return Project{}, err
	}
	if group.Path == "" {
		return Project{}, errors.New("GitLab group response did not include a path")
	}
	namespace := item.Path[:split]
	if namespace != group.Path && (!scope.IncludeSubgroups || !strings.HasPrefix(namespace, group.Path+"/")) {
		return Project{}, ErrProjectOutsideGroup
	}
	return item, nil
}
