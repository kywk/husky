package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/store"
)

var (
	ErrUnauthenticated = errors.New("authentication required")
	ErrForbidden       = errors.New("operation forbidden")
)

type subjectKey struct{}

func SubjectFromContext(ctx context.Context) (domain.Subject, bool) {
	subject, ok := ctx.Value(subjectKey{}).(domain.Subject)
	return subject, ok
}

// MembershipAuthorization 將 workspace 成員資格交給 PostgreSQL，平台讀取及移卡判斷可由對應模組注入。
type MembershipAuthorization struct {
	Store    *store.Store
	ReadRepo func(context.Context, domain.Subject, string, domain.RepositoryID) (bool, error)
	MoveCard func(context.Context, domain.Subject, provider.CardMoveScope) (bool, error)
}

func (a MembershipAuthorization) IsWorkspaceMember(ctx context.Context, subject domain.Subject, workspaceID string) (bool, error) {
	return a.Store.IsWorkspaceMember(ctx, subject.ID, workspaceID)
}

func (a MembershipAuthorization) CanReadRepository(ctx context.Context, subject domain.Subject, workspaceID string, repo domain.RepositoryID) (bool, error) {
	if a.ReadRepo == nil {
		return false, nil
	}
	return a.ReadRepo(ctx, subject, workspaceID, repo)
}

func (a MembershipAuthorization) CanMoveCard(ctx context.Context, subject domain.Subject, scope provider.CardMoveScope) (bool, error) {
	if a.MoveCard == nil {
		return false, nil
	}
	return a.MoveCard(ctx, subject, scope)
}

func (s *Server) authenticate(r *http.Request) (domain.Subject, error) {
	if s.devAdminEnabled && len(r.Header.Values("Authorization")) == 1 {
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			digest := sha256.Sum256([]byte(parts[1]))
			if subtle.ConstantTimeCompare(s.devAdminTokenHash[:], digest[:]) == 1 {
				return domain.Subject{ID: "development-admin", DevelopmentAdmin: true}, nil
			}
		}
	}
	if s.identity == nil {
		return domain.Subject{}, ErrUnauthenticated
	}
	subject, err := s.identity.Authenticate(r)
	if err != nil || strings.TrimSpace(subject.ID) == "" {
		return domain.Subject{}, ErrUnauthenticated
	}
	subject.DevelopmentAdmin = false
	return subject, nil
}

func (s *Server) hasGlobalAccess(subject domain.Subject) bool {
	return subject.DevelopmentAdmin || s.namedGlobalAdmin
}

// RequireGlobalAdmin checks the policy for operations reserved for global administrators.
func (s *Server) RequireGlobalAdmin(ctx context.Context) error {
	subject, ok := SubjectFromContext(ctx)
	if !ok {
		return ErrUnauthenticated
	}
	if !s.hasGlobalAccess(subject) {
		return ErrForbidden
	}
	return nil
}

func (s *Server) Workspace(ctx context.Context, id string) (store.Workspace, error) {
	subject, ok := SubjectFromContext(ctx)
	if !ok {
		return store.Workspace{}, ErrUnauthenticated
	}
	workspace, err := s.db.WorkspaceByID(ctx, id)
	if err != nil {
		return store.Workspace{}, err
	}
	allowed, err := s.canReadWorkspace(ctx, subject, workspace.ID)
	if err != nil {
		return store.Workspace{}, err
	}
	if !allowed {
		return store.Workspace{}, store.ErrNotFound
	}
	return workspace, nil
}

// RequireWorkspaceAdmin checks workspace visibility and management permission.
func (s *Server) RequireWorkspaceAdmin(ctx context.Context, id string) (store.Workspace, error) {
	workspace, err := s.Workspace(ctx, id)
	if err != nil {
		return store.Workspace{}, err
	}
	return workspace, s.requireWorkspaceRole(ctx, workspace.ID)
}

// RequireBoardAdmin checks repository visibility and workspace management permission.
func (s *Server) RequireBoardAdmin(ctx context.Context, id string) (store.Board, error) {
	board, err := s.Board(ctx, id)
	if err != nil {
		return store.Board{}, err
	}
	return board, s.requireWorkspaceRole(ctx, board.WorkspaceID)
}

func (s *Server) requireWorkspaceRole(ctx context.Context, workspaceID string) error {
	subject, _ := SubjectFromContext(ctx)
	allowed, err := s.canManageWorkspace(ctx, subject, workspaceID)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

func (s *Server) canManageWorkspace(ctx context.Context, subject domain.Subject, workspaceID string) (bool, error) {
	if s.hasGlobalAccess(subject) {
		return true, nil
	}
	return s.db.IsWorkspaceAdmin(ctx, subject.ID, workspaceID)
}

// Board 以看板的 workspace 和 repo 驗證請求主體，可用於直接網址及從其他資源回查。
func (s *Server) Board(ctx context.Context, id string) (store.Board, error) {
	subject, ok := SubjectFromContext(ctx)
	if !ok {
		return store.Board{}, ErrUnauthenticated
	}
	board, err := s.db.BoardByID(ctx, id)
	if err != nil {
		return store.Board{}, err
	}
	allowed, err := s.canReadWorkspace(ctx, subject, board.WorkspaceID)
	if err == nil && allowed {
		allowed, err = s.canReadRepo(ctx, subject, board)
	}
	if err != nil {
		return store.Board{}, err
	}
	if !allowed {
		return store.Board{}, store.ErrNotFound
	}
	return board, nil
}

// VisibleBoards 可供看板列表、摘要及計數共用。
func (s *Server) VisibleBoards(ctx context.Context, workspaceID string) ([]store.Board, error) {
	workspace, err := s.Workspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	boards, err := s.db.ListBoards(ctx, workspace.ID)
	if err != nil {
		return nil, err
	}
	subject, _ := SubjectFromContext(ctx)
	visible := make([]store.Board, 0, len(boards))
	for _, board := range boards {
		allowed, err := s.canReadRepo(ctx, subject, board)
		if err != nil {
			return nil, err
		}
		if allowed {
			visible = append(visible, board)
		}
	}
	return visible, nil
}

// AuthorizeCardMove 接收服務端查得的卡片及來源、目的列表範圍。
func (s *Server) AuthorizeCardMove(ctx context.Context, scope provider.CardMoveScope) error {
	board, err := s.Board(ctx, scope.BoardID)
	if err != nil {
		return err
	}
	if scope.WorkspaceID != board.WorkspaceID {
		return store.ErrNotFound
	}
	subject, _ := SubjectFromContext(ctx)
	if s.hasGlobalAccess(subject) {
		return nil
	}
	allowed, err := s.authorization.CanMoveCard(ctx, subject, scope)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

func (s *Server) canReadWorkspace(ctx context.Context, subject domain.Subject, workspaceID string) (bool, error) {
	if s.hasGlobalAccess(subject) {
		return true, nil
	}
	return s.authorization.IsWorkspaceMember(ctx, subject, workspaceID)
}

func (s *Server) canReadRepo(ctx context.Context, subject domain.Subject, board store.Board) (bool, error) {
	if s.hasGlobalAccess(subject) {
		return true, nil
	}
	return s.authorization.CanReadRepository(ctx, subject, board.WorkspaceID, board.Repository.RepositoryID)
}
