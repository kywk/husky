package store

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Store) CreateWorkspace(ctx context.Context, name string) (Workspace, error) {
	name, err := normalizeName(name)
	if err != nil {
		return Workspace{}, err
	}
	return scanWorkspace(s.pool.QueryRow(ctx, `INSERT INTO workspaces (name) VALUES ($1) RETURNING id, name`, name))
}

func (s *Store) WorkspaceByID(ctx context.Context, id string) (Workspace, error) {
	if !uuidPattern.MatchString(id) {
		return Workspace{}, ErrNotFound
	}
	workspace, err := scanWorkspace(s.pool.QueryRow(ctx, `SELECT id, name FROM workspaces WHERE id = $1`, id))
	return workspace, notFound(err)
}

func (s *Store) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name FROM workspaces ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Workspace, error) {
		return scanWorkspace(row)
	})
}

func (s *Store) IsWorkspaceMember(ctx context.Context, subjectID, workspaceID string) (bool, error) {
	if !uuidPattern.MatchString(workspaceID) {
		return false, nil
	}
	var isMember bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM workspace_memberships WHERE workspace_id = $1 AND subject_id = $2
	)`, workspaceID, subjectID).Scan(&isMember)
	return isMember, err
}

func (s *Store) IsWorkspaceAdmin(ctx context.Context, subjectID, workspaceID string) (bool, error) {
	if !uuidPattern.MatchString(workspaceID) {
		return false, nil
	}
	var isAdmin bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM workspace_memberships WHERE workspace_id = $1 AND subject_id = $2 AND role = 'admin'
	)`, workspaceID, subjectID).Scan(&isAdmin)
	return isAdmin, err
}

func scanWorkspace(row pgx.Row) (Workspace, error) {
	var workspace Workspace
	err := row.Scan(&workspace.ID, &workspace.Name)
	return workspace, err
}

func normalizeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 200 || strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("%w: name must be 1 to 200 characters", ErrInvalid)
	}
	return name, nil
}
