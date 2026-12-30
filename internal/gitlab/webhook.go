package gitlab

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"husky/internal/branchref"
	"husky/internal/domain"
	"husky/internal/provider"
)

var (
	ErrWebhookUnauthorized = errors.New("GitLab webhook authentication failed")
	ErrWebhookInvalid      = errors.New("invalid GitLab webhook")
	ErrWebhookIgnored      = errors.New("ignored GitLab webhook")
)

type WebhookBinding struct {
	Repository domain.RepositoryID
	Secret     string
}

// ResolveWebhook verifies that projectID is bound to connectionID.
// A missing connection or binding returns ErrWebhookUnauthorized.
type ResolveWebhook func(ctx context.Context, connectionID, projectID string) (WebhookBinding, error)

var _ provider.Webhook = (*Client)(nil)

func (c *Client) VerifyAndParse(ctx context.Context, connectionID string, headers http.Header, body []byte) (provider.Event, error) {
	tokens := headers.Values("X-Gitlab-Token")
	if len(tokens) != 1 || tokens[0] == "" {
		return provider.Event{}, ErrWebhookUnauthorized
	}
	var payload webhookPayload
	if json.Unmarshal(body, &payload) != nil || payload.Kind == "" {
		return provider.Event{}, ErrWebhookInvalid
	}
	projectID, ok := payload.projectID()
	if !ok {
		return provider.Event{}, ErrWebhookInvalid
	}
	if c.webhook == nil {
		return provider.Event{}, errors.New("GitLab webhook resolver is unavailable")
	}
	project := strconv.FormatInt(projectID, 10)
	binding, err := c.webhook(ctx, connectionID, project)
	if err != nil {
		return provider.Event{}, err
	}
	got, expected := sha256.Sum256([]byte(tokens[0])), sha256.Sum256([]byte(binding.Secret))
	if binding.Secret == "" || subtle.ConstantTimeCompare(got[:], expected[:]) != 1 ||
		binding.Repository.Provider != "gitlab" || binding.Repository.Instance == "" || binding.Repository.ProjectID != project {
		return provider.Event{}, ErrWebhookUnauthorized
	}
	var event provider.Event
	event.Repository = binding.Repository
	switch payload.Kind {
	case "push":
		branch, found := strings.CutPrefix(payload.Ref, branchPrefix)
		if headers.Get("X-Gitlab-Event") != "Push Hook" || !found || !validRefName(branch) {
			return provider.Event{}, ErrWebhookInvalid
		}
		if branchref.IsManagedBranch(payload.Ref) {
			return provider.Event{}, ErrWebhookIgnored
		}
		event.Kind, event.Ref = provider.EventBranchPush, payload.Ref
	case "pipeline":
		if headers.Get("X-Gitlab-Event") != "Pipeline Hook" || payload.Pipeline.ID <= 0 {
			return provider.Event{}, ErrWebhookInvalid
		}
		event.Kind, event.PipelineID = provider.EventCI, strconv.FormatInt(payload.Pipeline.ID, 10)
	default:
		return provider.Event{}, ErrWebhookIgnored
	}
	if event.ID, err = deliveryID(headers, body); err != nil {
		return provider.Event{}, err
	}
	return event, nil
}

type webhookPayload struct {
	Kind      string `json:"object_kind"`
	ProjectID int64  `json:"project_id"`
	Project   struct{ ID int64 }
	Ref       string
	Pipeline  struct {
		ID        int64
		ProjectID int64 `json:"project_id"`
	} `json:"object_attributes"`
}

// projectID 要求各欄位指向同一個專案，任一欄位矛盾即拒絕。
func (p webhookPayload) projectID() (int64, bool) {
	project := p.Project.ID
	for _, id := range []int64{p.ProjectID, p.Pipeline.ProjectID} {
		if id < 0 || (id > 0 && project > 0 && project != id) {
			return 0, false
		}
		if project == 0 {
			project = id
		}
	}
	return project, project > 0
}

// deliveryID 是重送去重的依據。
func deliveryID(headers http.Header, body []byte) (string, error) {
	for _, name := range []string{"Webhook-Id", "Idempotency-Key", "X-Gitlab-Webhook-UUID"} {
		if id := strings.TrimSpace(headers.Get(name)); id != "" {
			if len(id) > 256 || strings.ContainsAny(id, "\r\n\x00") {
				return "", ErrWebhookInvalid
			}
			return id, nil
		}
	}
	// Older GitLab deliveries may lack a stable retry identifier.
	digest := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(digest[:]), nil
}
