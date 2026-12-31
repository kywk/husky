package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/governance"
	"husky/internal/message"
	"husky/internal/secrets"
)

const gitLabTokenKeyEnv = "HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY"

var (
	ErrWorkspaceGitLabChanged = errors.New("workspace GitLab settings changed")
	ErrGitLabTokenKey         = errors.New("GitLab token encryption key is missing or invalid")
	ErrGitLabCredential       = errors.New("GitLab credential could not be read")
	groupIdentifierPattern    = regexp.MustCompile(`^[a-zA-Z0-9_.-]+(/[a-zA-Z0-9_.-]+)*$`)
)

type WorkspaceGitLab struct {
	Connection
	GroupIdentifier       string
	IncludeSubgroups      bool
	SkipTLSVerify         bool
	Revision              domain.Revision
	accessTokenCiphertext []byte
}

func (config WorkspaceGitLab) Authentication() string {
	switch {
	case config.accessTokenCiphertext != nil:
		return "token"
	case config.CredentialRef != "":
		return "environment"
	default:
		return "none"
	}
}

type WorkspaceGitLabInput struct {
	BaseURL          string          `json:"baseUrl"`
	GroupIdentifier  string          `json:"groupIdentifier"`
	IncludeSubgroups bool            `json:"includeSubgroups"`
	SkipTLSVerify    *bool           `json:"skipTlsVerify"`
	Authentication   string          `json:"authentication"`
	CredentialRef    string          `json:"credentialRef"`
	AccessToken      string          `json:"accessToken"`
	WebhookSecretRef string          `json:"webhookSecretRef"`
	ExpectedRevision domain.Revision `json:"expectedRevision"`
	// ActorID 由伺服器依登入身分填入，用於稽核事件。
	ActorID string `json:"-"`
}

const selectWorkspaceGitLab = `SELECT c.id, c.workspace_id, c.instance_id, i.base_url, c.credential_ref,
	c.webhook_secret_ref, c.workspace_managed, g.group_identifier, g.include_subgroups, g.revision,
	c.access_token_ciphertext, c.skip_tls_verify
	FROM workspace_gitlab_settings g JOIN connections c ON c.id = g.connection_id
	JOIN provider_instances i ON i.id = g.instance_id WHERE g.workspace_id = $1`

func (s *Store) WorkspaceGitLab(ctx context.Context, workspaceID string) (WorkspaceGitLab, error) {
	return scanWorkspaceGitLab(s.pool.QueryRow(ctx, selectWorkspaceGitLab, workspaceID))
}

func scanWorkspaceGitLab(row pgx.Row) (WorkspaceGitLab, error) {
	var config WorkspaceGitLab
	err := row.Scan(&config.ID, &config.WorkspaceID, &config.Instance, &config.BaseURL, &config.CredentialRef,
		&config.WebhookSecretRef, &config.WorkspaceManaged, &config.GroupIdentifier, &config.IncludeSubgroups,
		&config.Revision, &config.accessTokenCiphertext, &config.SkipTLSVerify)
	return config, notFound(err)
}

func normalizeWorkspaceGitLab(input *WorkspaceGitLabInput) (string, error) {
	baseURL, err := normalizeGitLabURL(input.BaseURL)
	if err != nil {
		return "", err
	}
	if input.SkipTLSVerify != nil && *input.SkipTLSVerify && !strings.HasPrefix(baseURL, "https://") {
		return "", fmt.Errorf("%w: %w", ErrInvalid, message.GitLabTLSRequiresHTTPS.Err())
	}
	input.GroupIdentifier = strings.TrimSpace(input.GroupIdentifier)
	if len(input.GroupIdentifier) > 1024 || (input.GroupIdentifier != "" && !groupIdentifierPattern.MatchString(input.GroupIdentifier)) {
		return "", fmt.Errorf("%w: %w", ErrInvalid, message.GitLabGroupInvalid.Err())
	}
	for part := range strings.SplitSeq(input.GroupIdentifier, "/") {
		if part == "." || part == ".." {
			return "", fmt.Errorf("%w: %w", ErrInvalid, message.GitLabGroupPathInvalid.Err())
		}
	}
	if input.WebhookSecretRef != "" && !secrets.ValidRef(input.WebhookSecretRef) {
		return "", fmt.Errorf("%w: %w", ErrInvalid, message.WebhookSecretRefInvalid.Err())
	}
	if err := secrets.CheckGitLabURL(baseURL); err != nil {
		return "", err
	}
	if input.WebhookSecretRef != "" {
		if err := secrets.CheckRef(input.WebhookSecretRef); err != nil {
			return "", err
		}
	}
	return baseURL, nil
}

func prepareGitLabCredential(workspaceID, baseURL string, input WorkspaceGitLabInput) ([]byte, error) {
	var ciphertext []byte
	switch input.Authentication {
	case "none":
		if input.AccessToken != "" || input.CredentialRef != "" {
			return nil, fmt.Errorf("%w: %w", ErrInvalid, message.GitLabAuthMismatch.Err())
		}
	case "environment":
		if input.AccessToken != "" || !secrets.ValidRef(input.CredentialRef) {
			return nil, fmt.Errorf("%w: %w", ErrInvalid, message.GitLabTokenRefInvalid.Err())
		}
		if err := secrets.CheckRef(input.CredentialRef); err != nil {
			return nil, err
		}
	case "token":
		if input.CredentialRef != "" || len(input.AccessToken) > 4096 ||
			strings.ContainsFunc(input.AccessToken, func(r rune) bool { return r < 33 || r > 126 }) {
			return nil, fmt.Errorf("%w: %w", ErrInvalid, message.GitLabTokenInvalid.Err())
		}
		if input.AccessToken != "" {
			box, err := gitLabTokenCipher()
			if err != nil {
				return nil, err
			}
			ciphertext = box.Seal(nil, nil, []byte(input.AccessToken), tokenContext(workspaceID, baseURL))
		}
	default:
		return nil, fmt.Errorf("%w: %w", ErrInvalid, message.GitLabAuthInvalid.Err())
	}
	return ciphertext, nil
}

func (s *Store) SaveWorkspaceGitLab(ctx context.Context, workspaceID string, input WorkspaceGitLabInput) (WorkspaceGitLab, error) {
	baseURL, err := normalizeWorkspaceGitLab(&input)
	if err != nil {
		return WorkspaceGitLab{}, err
	}
	ciphertext, err := prepareGitLabCredential(workspaceID, baseURL, input)
	if err != nil {
		return WorkspaceGitLab{}, err
	}
	input.IncludeSubgroups = input.GroupIdentifier != "" && input.IncludeSubgroups

	var config WorkspaceGitLab
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockWorkspace(ctx, tx, workspaceID); err != nil {
			return err
		}
		current, err := scanWorkspaceGitLab(tx.QueryRow(ctx, selectWorkspaceGitLab, workspaceID))
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if current.Revision != input.ExpectedRevision {
			return ErrWorkspaceGitLabChanged
		}
		keepToken := input.Authentication == "token" && ciphertext == nil
		if keepToken && (current.BaseURL != baseURL || current.accessTokenCiphertext == nil) {
			return fmt.Errorf("%w: %w", ErrInvalid, message.GitLabTokenRequired.Err())
		}
		skipTLSVerify := current.BaseURL == baseURL && current.SkipTLSVerify
		if input.SkipTLSVerify != nil {
			skipTLSVerify = *input.SkipTLSVerify
		}
		var instanceID, connectionID string
		if err := registerGitLabInstance(ctx, tx, baseURL, &instanceID); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO connections
			(workspace_id, instance_id, credential_ref, webhook_secret_ref, workspace_managed, access_token_ciphertext, skip_tls_verify)
			VALUES ($1, $2, $3, $4, true, $5, $6)
			ON CONFLICT (workspace_id, instance_id) WHERE workspace_managed DO UPDATE
			SET credential_ref = EXCLUDED.credential_ref, webhook_secret_ref = EXCLUDED.webhook_secret_ref,
			access_token_ciphertext = CASE WHEN $7 THEN connections.access_token_ciphertext ELSE EXCLUDED.access_token_ciphertext END,
			skip_tls_verify = EXCLUDED.skip_tls_verify
			RETURNING id`, workspaceID, instanceID, input.CredentialRef, input.WebhookSecretRef, ciphertext, skipTLSVerify, keepToken).Scan(&connectionID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO workspace_gitlab_settings
			(workspace_id, instance_id, connection_id, group_identifier, include_subgroups, revision)
			VALUES ($1, $2, $3, $4, $5, 1)
			ON CONFLICT (workspace_id) DO UPDATE
			SET instance_id = EXCLUDED.instance_id, connection_id = EXCLUDED.connection_id,
			group_identifier = EXCLUDED.group_identifier, include_subgroups = EXCLUDED.include_subgroups,
			revision = workspace_gitlab_settings.revision + 1`, workspaceID, instanceID, connectionID, input.GroupIdentifier, input.IncludeSubgroups)
		if err != nil {
			return err
		}
		config, err = scanWorkspaceGitLab(tx.QueryRow(ctx, selectWorkspaceGitLab, workspaceID))
		if err != nil || input.ActorID == "" {
			return err
		}
		return governance.Record(ctx, tx, governance.Event{WorkspaceID: workspaceID, ActorID: input.ActorID,
			Action: governance.GitLabConnectionSaved, SubjectID: config.ID, Detail: map[string]any{
				"baseUrl": config.BaseURL, "groupIdentifier": config.GroupIdentifier,
				"includeSubgroups": config.IncludeSubgroups, "skipTlsVerify": config.SkipTLSVerify,
				"authentication": config.Authentication(), "tokenReplaced": ciphertext != nil,
				"credentialRef": config.CredentialRef, "webhookSecretRef": config.WebhookSecretRef,
				"revision": config.Revision,
			}})
	})
	return config, err
}

func lockWorkspace(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	var id string
	return notFound(tx.QueryRow(ctx, `SELECT id FROM workspaces WHERE id = $1 FOR UPDATE`, workspaceID).Scan(&id))
}

func gitLabTokenCipher() (cipher.AEAD, error) {
	key, err := base64.StdEncoding.DecodeString(os.Getenv(gitLabTokenKeyEnv))
	if err != nil || len(key) != 32 {
		return nil, ErrGitLabTokenKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func tokenContext(workspaceID, baseURL string) []byte {
	return []byte("husky:gitlab:" + workspaceID + ":" + baseURL)
}

func (config WorkspaceGitLab) ResolveToken() (string, error) {
	return resolveGitLabCredential(config.Connection, config.CredentialRef, config.accessTokenCiphertext)
}

type GitLabAccess struct {
	Token         string
	SkipTLSVerify bool
}

// ResolveGitLabAccess reads the current credential and TLS policy for the same connection.
func (s *Store) ResolveGitLabAccess(ctx context.Context, connection Connection) (GitLabAccess, error) {
	var access GitLabAccess
	ref := connection.CredentialRef
	var ciphertext []byte
	if connection.WorkspaceManaged {
		err := s.pool.QueryRow(ctx, `SELECT credential_ref, access_token_ciphertext, skip_tls_verify FROM connections
			WHERE id = $1 AND workspace_id = $2 AND instance_id = $3 AND workspace_managed`,
			connection.ID, connection.WorkspaceID, connection.Instance).Scan(&ref, &ciphertext, &access.SkipTLSVerify)
		if err != nil {
			return GitLabAccess{}, notFound(err)
		}
	}
	var err error
	access.Token, err = resolveGitLabCredential(connection, ref, ciphertext)
	return access, err
}

func resolveGitLabCredential(connection Connection, ref string, ciphertext []byte) (string, error) {
	// 先確認目的地，未通過時不解密也不讀取任何機密。
	if err := secrets.CheckGitLabURL(connection.BaseURL); err != nil {
		return "", err
	}
	if ciphertext != nil {
		box, err := gitLabTokenCipher()
		if err != nil {
			return "", err
		}
		token, err := box.Open(nil, nil, ciphertext, tokenContext(connection.WorkspaceID, connection.BaseURL))
		if err != nil {
			return "", ErrGitLabCredential
		}
		return string(token), nil
	}
	if connection.WorkspaceManaged && ref == "" {
		return "", nil
	}
	token, err := secrets.Resolve(ref)
	if errors.Is(err, secrets.ErrRefNotAllowed) {
		return "", err
	}
	if err != nil {
		return "", ErrGitLabCredential
	}
	return token, nil
}

// RegisteredGitLabProjects only returns a link for boards in the current workspace.
func (s *Store) RegisteredGitLabProjects(ctx context.Context, config WorkspaceGitLab, projectIDs []string) (map[string]string, error) {
	return s.RegisteredGitLabProjectBoards(ctx, config.WorkspaceID, config.Instance, projectIDs)
}

// RegisteredGitLabProjectBoards retains an empty board ID for projects owned by another workspace.
func (s *Store) RegisteredGitLabProjectBoards(ctx context.Context, workspaceID, instanceID string, projectIDs []string) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.project_id, CASE WHEN b.workspace_id = $3 THEN b.id::text ELSE '' END
		FROM repositories r JOIN boards b ON b.repository_id = r.id
		WHERE r.instance_id = $1 AND r.project_id = ANY($2)`, instanceID, projectIDs, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	registered := make(map[string]string)
	for rows.Next() {
		var id, boardID string
		if err := rows.Scan(&id, &boardID); err != nil {
			return nil, err
		}
		registered[id] = boardID
	}
	return registered, rows.Err()
}
