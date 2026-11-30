package store

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"husky/internal/domain"
)

var secretRefPattern = regexp.MustCompile(`^env:[A-Za-z_][A-Za-z0-9_]*$`)

type Connection struct {
	ID, WorkspaceID, Instance, BaseURL, CredentialRef, WebhookSecretRef string
	WorkspaceManaged                                                    bool
}

type GitLabBinding struct {
	BaseURL          string `json:"baseUrl"`
	ProjectID        string `json:"projectId"`
	ProjectPath      string `json:"projectPath"`
	CredentialRef    string `json:"credentialRef"`
	WebhookSecretRef string `json:"webhookSecretRef"`

	WorkspaceConnectionID       string          `json:"-"`
	WorkspaceConnectionRevision domain.Revision `json:"-"`
	DefaultBranch               string          `json:"-"`
}

func (s *Store) ConnectionByID(ctx context.Context, id string) (Connection, error) {
	if !uuidPattern.MatchString(id) {
		return Connection{}, ErrNotFound
	}
	var conn Connection
	err := s.pool.QueryRow(ctx, `SELECT c.id, c.workspace_id, i.id, i.base_url, c.credential_ref, c.webhook_secret_ref, c.workspace_managed
		FROM connections c JOIN provider_instances i ON i.id = c.instance_id WHERE c.id = $1`, id).
		Scan(&conn.ID, &conn.WorkspaceID, &conn.Instance, &conn.BaseURL, &conn.CredentialRef, &conn.WebhookSecretRef, &conn.WorkspaceManaged)
	return conn, notFound(err)
}

// ResolveSecretRef 在需要呼叫平台時取得機密。
func ResolveSecretRef(ref string) (string, error) {
	if !secretRefPattern.MatchString(ref) {
		return "", errors.New("invalid secret reference")
	}
	value := os.Getenv(strings.TrimPrefix(ref, "env:"))
	if value == "" {
		return "", errors.New("secret reference is unset or empty")
	}
	return value, nil
}

func (gitlab GitLabBinding) normalized() (GitLabBinding, error) {
	baseURL, err := normalizeGitLabURL(gitlab.BaseURL)
	if err != nil {
		return GitLabBinding{}, err
	}
	projectID, err := strconv.ParseInt(gitlab.ProjectID, 10, 64)
	if err != nil || projectID <= 0 || strconv.FormatInt(projectID, 10) != gitlab.ProjectID {
		return GitLabBinding{}, fmt.Errorf("%w: gitlab.projectId must be a positive decimal ID string", ErrInvalid)
	}
	if gitlab.WorkspaceConnectionID == "" && !secretRefPattern.MatchString(gitlab.CredentialRef) {
		return GitLabBinding{}, fmt.Errorf("%w: gitlab.credentialRef must use env:NAME", ErrInvalid)
	}
	if gitlab.WebhookSecretRef != "" && !secretRefPattern.MatchString(gitlab.WebhookSecretRef) {
		return GitLabBinding{}, fmt.Errorf("%w: gitlab.webhookSecretRef must use env:NAME", ErrInvalid)
	}
	if strings.ContainsRune(gitlab.ProjectPath, 0) {
		return GitLabBinding{}, fmt.Errorf("%w: gitlab.projectPath contains a null character", ErrInvalid)
	}
	gitlab.BaseURL = baseURL
	gitlab.ProjectPath = strings.TrimSpace(gitlab.ProjectPath)
	return gitlab, nil
}

func normalizeGitLabURL(value string) (string, error) {
	invalid := fmt.Errorf("%w: gitlab.baseUrl must be an HTTP or HTTPS URL without credentials, query, or fragment", ErrInvalid)
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.User != nil || parsed.ForceQuery || parsed.RawQuery != "" || parsed.Fragment != "" || strings.ContainsRune(parsed.Path, 0) {
		return "", invalid
	}
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if host == "" {
		return "", invalid
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		host = ip.String()
	}
	port := parsed.Port()
	if port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 {
			return "", invalid
		}
		port = strconv.FormatUint(number, 10)
	}
	if port == "" || (parsed.Scheme == "http" && port == "80") || (parsed.Scheme == "https" && port == "443") {
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	} else {
		host = net.JoinHostPort(host, port)
	}
	basePath := path.Clean("/" + strings.TrimLeft(parsed.Path, "/"))
	if basePath == "/" {
		basePath = ""
	}
	canonical := url.URL{Scheme: parsed.Scheme, Host: host, Path: basePath}
	return canonical.String(), nil
}
