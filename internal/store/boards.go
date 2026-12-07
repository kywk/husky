package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"husky/internal/domain"
	"husky/internal/governance"
)

// Board 是清單及授權所需的資料。看板明細使用 domain.Board。
type Board struct {
	ID          string            `json:"id"`
	WorkspaceID string            `json:"workspaceId"`
	Name        string            `json:"name"`
	Repository  domain.Repository `json:"repository"`
	Revision    domain.Revision   `json:"revision"`
}

type Binding struct {
	Board      Board
	Connection Connection
	Settings   Settings
}

const boardFields = `b.id, b.workspace_id, b.name, b.revision, i.provider, i.id, r.project_id, r.project_path`
const boardFrom = ` FROM boards b
	JOIN repositories r ON r.id = b.repository_id
	JOIN provider_instances i ON i.id = r.instance_id`
const boardSelect = `SELECT ` + boardFields + boardFrom
const bindingSelect = `SELECT ` + boardFields + `,
	c.id, c.workspace_id, i.id, i.base_url, c.credential_ref, c.webhook_secret_ref, c.workspace_managed,
	b.base_branch, b.ticket_branch_pattern, b.ticket_key_pattern,
	b.scan_interval_seconds, b.debounce_seconds, b.debounce_max_seconds,
	b.dev_environment, b.sit_environment, b.uat_environment, b.production_environment, b.additional_ticket_branch_patterns` + boardFrom + `
	JOIN connections c ON c.id = r.connection_id`

func (s *Store) ListBoards(ctx context.Context, workspaceID string) ([]Board, error) {
	if !uuidPattern.MatchString(workspaceID) {
		return nil, ErrNotFound
	}
	rows, err := s.pool.Query(ctx, boardSelect+` WHERE b.workspace_id = $1 ORDER BY b.name, b.id`, workspaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Board, error) {
		return scanBoard(row)
	})
}

func (s *Store) BoardByID(ctx context.Context, id string) (Board, error) {
	if !uuidPattern.MatchString(id) {
		return Board{}, ErrNotFound
	}
	board, err := scanBoard(s.pool.QueryRow(ctx, boardSelect+` WHERE b.id = $1`, id))
	return board, notFound(err)
}

func (s *Store) BindingByBoard(ctx context.Context, boardID string) (Binding, error) {
	if !uuidPattern.MatchString(boardID) {
		return Binding{}, ErrNotFound
	}
	binding, err := scanBinding(s.pool.QueryRow(ctx, bindingSelect+` WHERE b.id = $1`, boardID))
	return binding, notFound(err)
}

func (s *Store) BindingByRepository(ctx context.Context, repo domain.RepositoryID) (Binding, error) {
	if !uuidPattern.MatchString(repo.Instance) {
		return Binding{}, ErrNotFound
	}
	binding, err := scanBinding(s.pool.QueryRow(ctx, bindingSelect+`
		WHERE i.provider = $1 AND i.id = $2 AND r.project_id = $3`, repo.Provider, repo.Instance, repo.ProjectID))
	return binding, notFound(err)
}

func (s *Store) BindingByConnection(ctx context.Context, connectionID, projectID string) (Binding, error) {
	if !uuidPattern.MatchString(connectionID) {
		return Binding{}, ErrNotFound
	}
	binding, err := scanBinding(s.pool.QueryRow(ctx, bindingSelect+`
		WHERE c.id = $1 AND r.project_id = $2`, connectionID, projectID))
	return binding, notFound(err)
}

func (s *Store) ListBindings(ctx context.Context) ([]Binding, error) {
	rows, err := s.pool.Query(ctx, bindingSelect+` ORDER BY b.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Binding, error) {
		return scanBinding(row)
	})
}

func (s *Store) CreateBoard(ctx context.Context, workspaceID, name string, gitlab GitLabBinding, patch SettingsPatch) (Board, error) {
	var board Board
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		board, err = CreateBoardTx(ctx, tx, workspaceID, name, gitlab, patch)
		return err
	})
	if err != nil {
		return Board{}, err
	}
	return board, nil
}

// CreateBoardTx registers a board in the caller's transaction so its initial configuration can be committed with it.
func CreateBoardTx(ctx context.Context, tx pgx.Tx, workspaceID, name string, gitlab GitLabBinding, patch SettingsPatch) (Board, error) {
	if !uuidPattern.MatchString(workspaceID) {
		return Board{}, ErrNotFound
	}
	var canonicalID string
	if err := tx.QueryRow(ctx, `SELECT id FROM workspaces WHERE id = $1`, workspaceID).Scan(&canonicalID); err != nil {
		return Board{}, notFound(err)
	}
	name, err := normalizeName(name)
	if err != nil {
		return Board{}, err
	}
	gitlab, err = gitlab.normalized()
	if err != nil {
		return Board{}, err
	}
	defaults := defaultSettings()
	if gitlab.DefaultBranch != "" {
		defaults.BaseBranch = gitlab.DefaultBranch
	}
	settings := patch.apply(defaults)
	if err := settings.validate(); err != nil {
		return Board{}, err
	}
	board := Board{
		WorkspaceID: canonicalID,
		Name:        name,
		Repository: domain.Repository{
			RepositoryID: domain.RepositoryID{Provider: "gitlab", ProjectID: gitlab.ProjectID},
			Path:         gitlab.ProjectPath,
		},
	}
	err = createBoard(ctx, tx, &board, gitlab, settings)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.ConstraintName == "repositories_platform_project_unique" {
			return Board{}, ErrRepoRegistered
		}
		return Board{}, err
	}
	// 沿用工作區連線的接入沒有異動連線設定。
	if gitlab.ActorID != "" && gitlab.WorkspaceConnectionID == "" {
		err = governance.Record(ctx, tx, governance.Event{BoardID: board.ID, ActorID: gitlab.ActorID,
			Action: governance.GitLabBoardConnected, SubjectID: board.ID, Detail: map[string]any{
				"baseUrl": gitlab.BaseURL, "projectPath": gitlab.ProjectPath,
				"credentialRef": gitlab.CredentialRef, "webhookSecretRef": gitlab.WebhookSecretRef,
			}})
		if err != nil {
			return Board{}, err
		}
	}
	return board, nil
}

func createBoard(ctx context.Context, tx pgx.Tx, board *Board, gitlab GitLabBinding, settings Settings) error {
	connectionID, err := boardConnection(ctx, tx, board, gitlab)
	if err != nil {
		return err
	}
	var repositoryID string
	err = tx.QueryRow(ctx, `INSERT INTO repositories (workspace_id, instance_id, connection_id, project_id, project_path)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`, board.WorkspaceID, board.Repository.Instance,
		connectionID, board.Repository.ProjectID, board.Repository.Path).Scan(&repositoryID)
	if err != nil {
		return fmt.Errorf("register repository: %w", err)
	}
	args := append([]any{board.WorkspaceID, repositoryID, board.Name}, settings.values()...)
	err = tx.QueryRow(ctx, `INSERT INTO boards (workspace_id, repository_id, name, base_branch, ticket_branch_pattern,
		ticket_key_pattern, scan_interval_seconds, debounce_seconds, debounce_max_seconds,
		dev_environment, sit_environment, uat_environment, production_environment, additional_ticket_branch_patterns)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		RETURNING id, revision`, args...).Scan(&board.ID, &board.Revision)
	if err != nil {
		return fmt.Errorf("create board: %w", err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO board_lists (board_id, kind, position)
		VALUES ($1, $2, 0), ($1, $3, 1), ($1, $4, 2)`, board.ID, domain.ListLocal, domain.ListDEV, domain.ListSIT)
	return err
}

func registerGitLabInstance(ctx context.Context, tx pgx.Tx, baseURL string, id *string) error {
	return tx.QueryRow(ctx, `INSERT INTO provider_instances (provider, base_url) VALUES ('gitlab', $1)
		ON CONFLICT (provider, base_url) DO UPDATE SET base_url = EXCLUDED.base_url RETURNING id`, baseURL).Scan(id)
}

func boardConnection(ctx context.Context, tx pgx.Tx, board *Board, gitlab GitLabBinding) (string, error) {
	if gitlab.WorkspaceConnectionID != "" {
		if err := lockWorkspace(ctx, tx, board.WorkspaceID); err != nil {
			return "", err
		}
		var connectionID string
		err := tx.QueryRow(ctx, `SELECT connection_id, instance_id FROM workspace_gitlab_settings
			WHERE workspace_id = $1 AND connection_id = $2 AND revision = $3`,
			board.WorkspaceID, gitlab.WorkspaceConnectionID, gitlab.WorkspaceConnectionRevision).
			Scan(&connectionID, &board.Repository.Instance)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrWorkspaceGitLabChanged
		}
		return connectionID, err
	}
	if err := registerGitLabInstance(ctx, tx, gitlab.BaseURL, &board.Repository.Instance); err != nil {
		return "", fmt.Errorf("register GitLab instance: %w", err)
	}
	var connectionID string
	err := tx.QueryRow(ctx, `INSERT INTO connections (workspace_id, instance_id, credential_ref, webhook_secret_ref)
		VALUES ($1, $2, $3, $4) RETURNING id`, board.WorkspaceID, board.Repository.Instance,
		gitlab.CredentialRef, gitlab.WebhookSecretRef).Scan(&connectionID)
	return connectionID, err
}

func (board *Board) scanTargets() []any {
	return []any{&board.ID, &board.WorkspaceID, &board.Name, &board.Revision,
		&board.Repository.Provider, &board.Repository.Instance, &board.Repository.ProjectID, &board.Repository.Path}
}

func scanBoard(row pgx.Row) (Board, error) {
	var board Board
	err := row.Scan(board.scanTargets()...)
	return board, err
}

func scanBinding(row pgx.Row) (Binding, error) {
	var binding Binding
	connection := &binding.Connection
	settings := &binding.Settings
	err := row.Scan(append(binding.Board.scanTargets(),
		&connection.ID, &connection.WorkspaceID, &connection.Instance, &connection.BaseURL,
		&connection.CredentialRef, &connection.WebhookSecretRef, &connection.WorkspaceManaged,
		&settings.BaseBranch, &settings.TicketBranchPattern, &settings.TicketKeyPattern,
		&settings.ScanIntervalSeconds, &settings.DebounceSeconds, &settings.DebounceMaxSeconds,
		&settings.Environments.DEV, &settings.Environments.SIT, &settings.Environments.UAT, &settings.ProductionEnvironment,
		&settings.AdditionalTicketBranchPatterns)...)
	return binding, err
}
