package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"husky/internal/artifacts"
	"husky/internal/domain"
	"husky/internal/secrets"
)

// ArtifactRunner verifies CI identities against the GitLab instance selected by
// Husky's dispatch ledger. JWT claims never select the key server or API host.
type ArtifactRunner struct {
	client *Client
	mu     sync.Mutex
	keys   map[string]*jose.JSONWebKeySet
}

func NewArtifactRunner(client *Client) *ArtifactRunner {
	return &ArtifactRunner{client: client, keys: make(map[string]*jose.JSONWebKeySet)}
}

func (r *ArtifactRunner) verify(ctx context.Context, issuer, raw string) ([]byte, error) {
	signed, err := jose.ParseSignedCompact(raw, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	cached := r.keys[issuer]
	r.mu.Unlock()
	if cached != nil {
		if payload, err := signed.Verify(cached); err == nil {
			return payload, nil
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/oauth/discovery/keys", nil)
	if err != nil {
		return nil, err
	}
	resp, err := r.client.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var keys jose.JSONWebKeySet
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&keys) != nil {
		return nil, errors.New("invalid GitLab signing keys")
	}
	payload, err := signed.Verify(&keys)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.keys[issuer] = &keys
	r.mu.Unlock()
	return payload, nil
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
	payload, err := r.verify(ctx, issuer, raw)
	if err != nil {
		return artifacts.JobIdentity{}, err
	}
	var claims struct {
		Issuer      string       `json:"iss"`
		Audience    jwt.Audience `json:"aud"`
		Expiry      int64        `json:"exp"`
		ProjectID   json.Number  `json:"job_project_id"`
		PipelineID  json.Number  `json:"pipeline_id"`
		JobID       json.Number  `json:"job_id"`
		NotBefore   int64        `json:"nbf"`
		Ref         string       `json:"ref"`
		RefPath     string       `json:"ref_path"`
		RefType     string       `json:"ref_type"`
		SHA         string       `json:"sha"`
		Environment string       `json:"environment"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return artifacts.JobIdentity{}, err
	}
	ref := fullBranch(claims.Ref)
	now := time.Now()
	if !positiveID(claims.ProjectID.String()) || !positiveID(claims.PipelineID.String()) || !positiveID(claims.JobID.String()) ||
		claims.Ref == "" || claims.RefType != "branch" || (claims.RefPath != "" && claims.RefPath != ref) ||
		!validSHA(claims.SHA) || claims.Environment == "" || claims.NotBefore <= 0 || now.Before(time.Unix(claims.NotBefore, 0)) || !now.Before(time.Unix(claims.Expiry, 0)) || claims.Issuer != issuer || audience == "" || !claims.Audience.Contains(audience) {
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
