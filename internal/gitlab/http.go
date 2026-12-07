// Package gitlab implements the Husky provider contracts using the GitLab v4 API.
package gitlab

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"husky/internal/domain"
	"husky/internal/metrics"
	"husky/internal/secrets"
)

const (
	pageSize       = 100
	maxResponse    = 8 << 20
	requestTimeout = 15 * time.Second
)

type Connection struct {
	BaseURL        string
	AccessToken    string
	AllowAnonymous bool
	SkipTLSVerify  bool
	Environments   map[domain.Environment]string
}

type ResolveRepository func(context.Context, domain.RepositoryID) (Connection, error)

type Client struct {
	http           *http.Client
	httpSkipVerify *http.Client
	repository     ResolveRepository
	webhook        ResolveWebhook
}

func New(client *http.Client, repository ResolveRepository, webhook ResolveWebhook) *Client {
	if client == nil {
		client = http.DefaultClient
	}
	verified := *client
	if verified.Timeout == 0 {
		verified.Timeout = requestTimeout
	}
	// The service token belongs to the configured GitLab instance.
	verified.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{
		http: &verified, httpSkipVerify: clientSkippingTLSVerification(verified),
		repository: repository, webhook: webhook,
	}
}

func clientSkippingTLSVerification(client http.Client) *http.Client {
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	transport, ok := base.(*http.Transport)
	if !ok {
		return nil
	}
	cloned := transport.Clone()
	if cloned.TLSClientConfig == nil {
		cloned.TLSClientConfig = &tls.Config{}
	}
	// Use a separate connection pool for the explicit per-connection exception.
	cloned.TLSClientConfig.InsecureSkipVerify = true
	client.Transport = cloned
	return &client
}

func (c *Client) clientFor(skipTLSVerify bool) *http.Client {
	if skipTLSVerify {
		return c.httpSkipVerify
	}
	return c.http
}

type project struct {
	http       *http.Client
	api        string
	id         string
	connection Connection
}

func (c *Client) project(ctx context.Context, repo domain.RepositoryID) (project, error) {
	if repo.Provider != "gitlab" || repo.Instance == "" || !positiveID(repo.ProjectID) {
		return project{}, errors.New("invalid GitLab repository identity")
	}
	if c.repository == nil {
		return project{}, errors.New("GitLab repository resolver is unavailable")
	}
	connection, err := c.repository(ctx, repo)
	if err != nil {
		return project{}, fmt.Errorf("resolve GitLab repository: %w", err)
	}
	base, err := url.Parse(connection.BaseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
		return project{}, errors.New("invalid GitLab base URL")
	}
	if err := secrets.CheckGitLabURL(connection.BaseURL); err != nil {
		return project{}, err
	}
	if !connection.AllowAnonymous && strings.TrimSpace(connection.AccessToken) == "" {
		return project{}, errors.New("GitLab service token is unavailable")
	}
	return project{
		http: c.clientFor(connection.SkipTLSVerify), api: strings.TrimRight(base.String(), "/") + "/api/v4/projects/" + repo.ProjectID,
		id: repo.ProjectID, connection: connection,
	}, nil
}

type apiError struct {
	status  int
	message json.RawMessage
}

func (e *apiError) Error() string {
	return fmt.Sprintf("GitLab API returned HTTP %d", e.status)
}

func (e *apiError) HTTPStatus() int { return e.status }

func (e *apiError) hasMessage(want string) bool {
	var message string
	return json.Unmarshal(e.message, &message) == nil && message == want
}

func (p project) request(ctx context.Context, method, path string, query url.Values, input, output any) (http.Header, error) {
	if p.http == nil {
		return nil, errors.New("GitLab TLS exception is unavailable with the configured HTTP transport")
	}
	endpoint := p.api + path
	if len(query) != 0 {
		endpoint += "?" + query.Encode()
	}
	var body io.Reader
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("prepare GitLab request: %w", err)
	}
	if p.connection.AccessToken != "" {
		request.Header.Set("PRIVATE-TOKEN", p.connection.AccessToken)
	}
	request.Header.Set("Accept", "application/json")
	if input != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := p.http.Do(request)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			metrics.GitLabError(metrics.GitLabTransport)
		}
		return nil, err
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		const maxError = 4096
		countStatus(response.StatusCode)
		failure := &apiError{status: response.StatusCode}
		data, err := io.ReadAll(io.LimitReader(response.Body, maxError+1))
		if err == nil && len(data) <= maxError {
			var body struct{ Message json.RawMessage }
			if json.Unmarshal(data, &body) == nil {
				failure.message = body.Message
			}
		}
		return nil, failure
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil {
		return nil, fmt.Errorf("read GitLab response: %w", err)
	}
	if len(data) > maxResponse {
		return nil, errors.New("GitLab response exceeded size limit")
	}
	if err := json.Unmarshal(data, output); err != nil {
		return nil, fmt.Errorf("decode GitLab response: %w", err)
	}
	return response.Header, nil
}

// countStatus 只累計代表連線、權限或服務異常的狀態；404 等是正常查詢結果。
func countStatus(status int) {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		metrics.GitLabError(metrics.GitLabAuth)
	case status == http.StatusTooManyRequests:
		metrics.GitLabError(metrics.GitLabRateLimited)
	case status >= http.StatusInternalServerError:
		metrics.GitLabError(metrics.GitLabServer)
	}
}

func positiveID(value string) bool {
	id, err := strconv.ParseInt(value, 10, 64)
	return err == nil && id > 0 && value == strconv.FormatInt(id, 10)
}

func getPage[T any](ctx context.Context, p project, path string, query url.Values, number int) ([]T, int, error) {
	query.Set("per_page", strconv.Itoa(pageSize))
	query.Set("page", strconv.Itoa(number))
	var items []T
	headers, err := p.request(ctx, http.MethodGet, path, query, nil, &items)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		return nil, 0, errors.New("GitLab page did not contain an array")
	}
	next, err := nextPage(headers, number, len(items))
	return items, next, err
}

func nextPage(headers http.Header, current, count int) (int, error) {
	next := headers.Get("X-Next-Page")
	for _, field := range headers.Values("Link") {
		for _, link := range strings.Split(field, ",") {
			if !strings.Contains(link, `rel="next"`) {
				continue
			}
			start, end := strings.IndexByte(link, '<'), strings.IndexByte(link, '>')
			if start < 0 || end <= start+1 {
				return 0, errors.New("invalid GitLab pagination link")
			}
			url, err := url.Parse(link[start+1 : end])
			if err != nil || url.Query().Get("page") == "" {
				return 0, errors.New("invalid GitLab pagination link")
			}
			page := url.Query().Get("page")
			if next != "" && next != page {
				return 0, errors.New("conflicting GitLab pagination headers")
			}
			next = page
		}
	}
	if next != "" {
		number, err := strconv.Atoi(next)
		if err != nil || number <= current || number-current != 1 {
			return 0, errors.New("non-sequential GitLab page")
		}
		return number, nil
	}
	if total := headers.Get("X-Total-Pages"); total != "" {
		number, err := strconv.Atoi(total)
		if err != nil || number > current {
			return 0, errors.New("GitLab page is missing its continuation")
		}
		return 0, nil
	}
	if len(headers.Values("X-Next-Page")) == 0 && len(headers.Values("Link")) == 0 && count >= pageSize {
		return 0, errors.New("full GitLab page without pagination headers")
	}
	return 0, nil
}
