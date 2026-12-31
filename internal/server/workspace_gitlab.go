package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"husky/internal/domain"
	"husky/internal/message"
	"husky/internal/provider"
	"husky/internal/store"
)

// WorkspaceProjectCatalog lists visible projects and rechecks the selected project
// against the current scope before creating a board.
type WorkspaceProjectCatalog interface {
	ListProjects(ctx context.Context, scope provider.ProjectScope, search, cursor string) ([]provider.Project, string, error)
	ProjectInScope(ctx context.Context, scope provider.ProjectScope, id string) (provider.Project, error)
}

type workspaceGitLabResponse struct {
	BaseURL          string          `json:"baseUrl"`
	GroupIdentifier  string          `json:"groupIdentifier"`
	IncludeSubgroups bool            `json:"includeSubgroups"`
	SkipTLSVerify    bool            `json:"skipTlsVerify"`
	Authentication   string          `json:"authentication"`
	CredentialRef    string          `json:"credentialRef"`
	WebhookSecretRef string          `json:"webhookSecretRef"`
	Revision         domain.Revision `json:"revision"`
}

func writeWorkspaceGitLab(w http.ResponseWriter, config store.WorkspaceGitLab) {
	WriteJSON(w, http.StatusOK, workspaceGitLabResponse{
		BaseURL: config.BaseURL, GroupIdentifier: config.GroupIdentifier, IncludeSubgroups: config.IncludeSubgroups,
		SkipTLSVerify: config.SkipTLSVerify, Authentication: config.Authentication(), CredentialRef: config.CredentialRef,
		WebhookSecretRef: config.WebhookSecretRef, Revision: config.Revision,
	})
}

func (s *Server) getWorkspaceGitLab(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := s.Workspace(ctx, r.PathValue("id"))
	if err != nil {
		WriteError(w, err)
		return
	}
	config, err := s.db.WorkspaceGitLab(ctx, workspace.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		WriteError(w, err)
		return
	}
	writeWorkspaceGitLab(w, config)
}

func (s *Server) saveWorkspaceGitLab(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := s.Workspace(ctx, r.PathValue("id"))
	if err != nil {
		WriteError(w, err)
		return
	}
	input, err := ReadJSON[store.WorkspaceGitLabInput](w, r)
	if err != nil {
		WriteError(w, err)
		return
	}
	subject, _ := SubjectFromContext(ctx)
	input.ActorID = subject.ID
	config, err := s.db.SaveWorkspaceGitLab(ctx, workspace.ID, input)
	if err != nil {
		WriteError(w, err)
		return
	}
	writeWorkspaceGitLab(w, config)
}

func (s *Server) workspaceProjectScope(w http.ResponseWriter, r *http.Request, revision domain.Revision) (store.WorkspaceGitLab, provider.ProjectScope, bool) {
	ctx := r.Context()
	workspace, err := s.Workspace(ctx, r.PathValue("id"))
	if err != nil {
		WriteError(w, err)
		return store.WorkspaceGitLab{}, provider.ProjectScope{}, false
	}
	config, err := s.db.WorkspaceGitLab(ctx, workspace.ID)
	if err != nil {
		WriteError(w, err)
		return config, provider.ProjectScope{}, false
	}
	if config.Revision != revision {
		WriteError(w, store.ErrWorkspaceGitLabChanged)
		return config, provider.ProjectScope{}, false
	}
	if s.projectCatalog == nil {
		WriteProblem(w, http.StatusServiceUnavailable, "gitlab_projects_unavailable", message.GitLabCatalogMissing)
		return config, provider.ProjectScope{}, false
	}
	token, err := config.ResolveToken()
	if err != nil {
		WriteError(w, err)
		return config, provider.ProjectScope{}, false
	}
	return config, provider.ProjectScope{
		BaseURL: config.BaseURL, AccessToken: token,
		GroupIdentifier: config.GroupIdentifier, IncludeSubgroups: config.IncludeSubgroups, SkipTLSVerify: config.SkipTLSVerify,
	}, true
}

type listedGitLabProject struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Path          string `json:"path"`
	DefaultBranch string `json:"defaultBranch"`
	Visibility    string `json:"visibility"`
	Archived      bool   `json:"archived"`
	Registered    bool   `json:"registered"`
	BoardID       string `json:"boardId,omitempty"`
}

func (s *Server) listWorkspaceGitLabProjects(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	params := r.URL.Query()
	revision, err := strconv.ParseInt(params.Get("revision"), 10, 64)
	search, cursor := strings.TrimSpace(params.Get("search")), params.Get("cursor")
	if err != nil || revision <= 0 || len(search) > 256 || len(cursor) > 19 {
		WriteError(w, fmt.Errorf("%w: %w", store.ErrInvalid, message.GitLabQueryInvalid.Err()))
		return
	}
	config, scope, ok := s.workspaceProjectScope(w, r, domain.Revision(revision))
	if !ok {
		return
	}
	projects, next, err := s.projectCatalog.ListProjects(ctx, scope, search, cursor)
	if err != nil {
		writeGitLabProjectError(w, err)
		return
	}
	ids := make([]string, 0, len(projects))
	for _, project := range projects {
		ids = append(ids, project.ID)
	}
	registered, err := s.db.RegisteredGitLabProjects(ctx, config, ids)
	if err != nil {
		WriteError(w, err)
		return
	}
	items := make([]listedGitLabProject, 0, len(projects))
	for _, project := range projects {
		boardID, exists := registered[project.ID]
		items = append(items, listedGitLabProject{
			ID: project.ID, Name: project.Name, Path: project.Path, DefaultBranch: project.DefaultBranch,
			Visibility: project.Visibility, Archived: project.Archived, Registered: exists, BoardID: boardID,
		})
	}
	WriteJSON(w, http.StatusOK, gitLabProjectPage{items, next})
}

type gitLabProjectPage struct {
	Items      []listedGitLabProject `json:"items"`
	NextCursor string                `json:"nextCursor,omitempty"`
}

type workspaceGitLabProject struct {
	ProjectID string          `json:"projectId"`
	Revision  domain.Revision `json:"revision"`
}

func (s *Server) projectBinding(w http.ResponseWriter, r *http.Request, selection workspaceGitLabProject) (store.GitLabBinding, bool) {
	id, err := strconv.ParseInt(selection.ProjectID, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != selection.ProjectID || selection.Revision <= 0 {
		WriteError(w, fmt.Errorf("%w: %w", store.ErrInvalid, message.GitLabProjectInvalid.Err()))
		return store.GitLabBinding{}, false
	}
	config, scope, ok := s.workspaceProjectScope(w, r, selection.Revision)
	if !ok {
		return store.GitLabBinding{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	project, err := s.projectCatalog.ProjectInScope(ctx, scope, selection.ProjectID)
	if err != nil {
		writeGitLabProjectError(w, err)
		return store.GitLabBinding{}, false
	}
	if project.Archived {
		WriteError(w, fmt.Errorf("%w: %w", store.ErrInvalid, message.GitLabProjectArchived.Err()))
		return store.GitLabBinding{}, false
	}
	return store.GitLabBinding{
		BaseURL: config.BaseURL, ProjectID: project.ID, ProjectPath: project.Path, DefaultBranch: project.DefaultBranch,
		WorkspaceConnectionID: config.ID, WorkspaceConnectionRevision: config.Revision,
	}, true
}

func writeGitLabProjectError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	var problem message.Message
	var certError *tls.CertificateVerificationError
	switch {
	case errors.Is(err, provider.ErrProjectCursor):
		WriteError(w, fmt.Errorf("%w: %w", store.ErrInvalid, message.GitLabCursorInvalid.Err()))
		return
	case errors.Is(err, provider.ErrProjectOutsideGroup):
		WriteError(w, fmt.Errorf("%w: %w", store.ErrInvalid, message.GitLabProjectOutsideGroup.Err()))
		return
	case errors.Is(err, provider.ErrProjectAccessDenied):
		problem = message.GitLabAccessDenied
	case errors.Is(err, provider.ErrProjectNotFound):
		problem = message.GitLabNotFound
	case errors.Is(err, provider.ErrProjectRateLimited):
		status = http.StatusServiceUnavailable
		problem = message.GitLabRateLimited
	case errors.As(err, &certError):
		problem = message.GitLabTLSFailed
	default:
		problem = message.GitLabUnavailable
	}
	WriteProblem(w, status, "gitlab_projects_unavailable", problem)
}
