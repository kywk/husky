package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"husky/internal/artifacts"
	"husky/internal/domain"
	"husky/internal/secrets"
)

// ArtifactRunner verifies CI identities against the GitLab instance selected by
// Husky's dispatch ledger. JWT claims never select the key server or API host.
type ArtifactRunner struct {
	client *Client
	mu     sync.Mutex
	keys   map[string]*oidc.RemoteKeySet
}

func NewArtifactRunner(client *Client) *ArtifactRunner {
	return &ArtifactRunner{client: client, keys: make(map[string]*oidc.RemoteKeySet)}
}

func (r *ArtifactRunner) keySet(issuer string) *oidc.RemoteKeySet {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.keys[issuer] == nil {
		ctx := oidc.ClientContext(context.Background(), r.client.http)
		r.keys[issuer] = oidc.NewRemoteKeySet(ctx, issuer+"/oauth/discovery/keys")
	}
	return r.keys[issuer]
}

func (r *ArtifactRunner) Authenticate(ctx context.Context, issuer, audience, raw string) (artifacts.JobIdentity, error) {
	issuer = strings.TrimRight(issuer, "/")
	base, err := url.Parse(issuer)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
		return artifacts.JobIdentity{}, errors.New("CI identity requires a configured HTTPS GitLab issuer")
	}
	if err := secrets.CheckGitLabURL(issuer); err != nil {
		return artifacts.JobIdentity{}, err
	}
	verifier := oidc.NewVerifier(issuer, r.keySet(issuer), &oidc.Config{ClientID: audience, SupportedSigningAlgs: []string{oidc.RS256}})
	id, err := verifier.Verify(ctx, raw)
	if err != nil {
		return artifacts.JobIdentity{}, err
	}
	var claims struct {
		ProjectID   json.Number `json:"job_project_id"`
		PipelineID  json.Number `json:"pipeline_id"`
		JobID       json.Number `json:"job_id"`
		NotBefore   int64       `json:"nbf"`
		Ref         string      `json:"ref"`
		RefPath     string      `json:"ref_path"`
		RefType     string      `json:"ref_type"`
		SHA         string      `json:"sha"`
		Environment string      `json:"environment"`
	}
	if err := id.Claims(&claims); err != nil {
		return artifacts.JobIdentity{}, err
	}
	ref := fullBranch(claims.Ref)
	now := time.Now()
	if !positiveID(claims.ProjectID.String()) || !positiveID(claims.PipelineID.String()) || !positiveID(claims.JobID.String()) ||
		claims.Ref == "" || claims.RefType != "branch" || (claims.RefPath != "" && claims.RefPath != ref) ||
		!validSHA(claims.SHA) || claims.Environment == "" || claims.NotBefore <= 0 || now.Before(time.Unix(claims.NotBefore, 0)) || !now.Before(id.Expiry) {
		return artifacts.JobIdentity{}, errors.New("invalid GitLab CI job identity claims")
	}
	return artifacts.JobIdentity{
		ProjectID: claims.ProjectID.String(), PipelineID: claims.PipelineID.String(), JobID: claims.JobID.String(),
		Ref: ref, SHA: claims.SHA, Environment: claims.Environment,
	}, nil
}

func (r *ArtifactRunner) MatchesJob(ctx context.Context, repo domain.RepositoryID, issuer string, want artifacts.JobIdentity, name string) (bool, error) {
	p, err := r.client.project(ctx, repo)
	if err != nil {
		return false, err
	}
	if p.id != want.ProjectID || !positiveID(want.JobID) || strings.TrimRight(p.connection.BaseURL, "/") != strings.TrimRight(issuer, "/") {
		return false, nil
	}
	// Read authoritative job metadata with verified TLS even when the repo
	// connection allows a TLS exception for other operations.
	p.http = r.client.http
	var job struct {
		ID       int64
		Name     string
		Ref      string
		Tag      bool
		Pipeline pipeline
		Commit   struct{ ID string }
	}
	if _, err := p.request(ctx, http.MethodGet, "/jobs/"+want.JobID, nil, nil, &job); err != nil {
		var response *apiError
		if errors.As(err, &response) && response.status == http.StatusNotFound {
			return false, nil
		}
		return false, err
	}
	return strconv.FormatInt(job.ID, 10) == want.JobID && job.Name == name && !job.Tag &&
		fullBranch(job.Ref) == want.Ref && strings.EqualFold(job.Commit.ID, want.SHA) &&
		strconv.FormatInt(job.Pipeline.ProjectID, 10) == want.ProjectID && job.Pipeline.link().ID == want.PipelineID &&
		fullBranch(job.Pipeline.Ref) == want.Ref && strings.EqualFold(job.Pipeline.SHA, want.SHA), nil
}
