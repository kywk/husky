package gitlab

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"husky/internal/domain"
)

type artifactTransport func(*http.Request) (*http.Response, error)

func (f artifactTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestArtifactRunnerVerifiesGitLabOIDCAndAuthoritativeJob(t *testing.T) {
	const issuer, audience = "https://git.example.test/gitlab", "https://husky.example.test/artifacts"
	const projectID, pipelineID, jobID = "101", "1011", "911"
	sha := strings.Repeat("a", 40)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	base64URL := base64.RawURLEncoding
	n := base64URL.EncodeToString(key.N.Bytes())
	e := base64URL.EncodeToString(big.NewInt(int64(key.E)).Bytes())
	keys := fmt.Sprintf(`{"keys":[{"kid":"gitlab-key","kty":"RSA","alg":"RS256","n":%q,"e":%q}]}`, n, e)
	jobPipeline, jobStatus := pipelineID, http.StatusOK
	var keyRequests int
	transport := artifactTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		status := http.StatusOK
		switch r.URL.String() {
		case issuer + "/oauth/discovery/keys":
			if len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("PRIVATE-TOKEN")) != 0 {
				t.Error("identity keys request carried credentials")
			}
			keyRequests++
			body = keys
		case issuer + "/api/v4/projects/" + projectID + "/jobs/" + jobID:
			status = jobStatus
			body = fmt.Sprintf(`{"id":%s,"name":"deploy_sit","ref":"preview/test","commit":{"id":%q},
				"pipeline":{"id":%s,"project_id":%s,"sha":%q,"ref":"preview/test"}}`, jobID, sha, jobPipeline, projectID, sha)
		default:
			t.Errorf("unexpected GitLab request %s", r.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	runner := NewArtifactRunner(New(&http.Client{Transport: transport}, func(_ context.Context, _ domain.RepositoryID) (Connection, error) {
		return Connection{BaseURL: issuer, AllowAnonymous: true, SkipTLSVerify: true}, nil
	}, nil))

	mint := func(changes map[string]any, signingKey *rsa.PrivateKey) string {
		t.Helper()
		now := time.Now().Unix()
		claims := map[string]any{
			"iss": issuer, "aud": audience, "sub": "project_path:commerce/cms:ref_type:branch:ref:preview/test",
			"exp": now + 300, "nbf": now - 1, "job_project_id": projectID, "project_id": projectID,
			"pipeline_id": pipelineID, "job_id": jobID, "ref": "preview/test", "ref_type": "branch",
			"ref_path": "refs/heads/preview/test", "sha": sha, "environment": "staging/canary",
		}
		for name, value := range changes {
			claims[name] = value
		}
		payload, err := json.Marshal(claims)
		if err != nil {
			t.Fatal(err)
		}
		message := base64URL.EncodeToString([]byte(`{"alg":"RS256","kid":"gitlab-key"}`)) + "." + base64URL.EncodeToString(payload)
		digest := sha256.Sum256([]byte(message))
		signed, err := rsa.SignPKCS1v15(rand.Reader, signingKey, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return message + "." + base64URL.EncodeToString(signed)
	}
	ctx := t.Context()
	identity, err := runner.Authenticate(ctx, issuer, audience, mint(nil, key))
	if err != nil || identity.ProjectID != projectID || identity.PipelineID != pipelineID || identity.JobID != jobID ||
		identity.Ref != "refs/heads/preview/test" || identity.SHA != sha || identity.Environment != "staging/canary" {
		t.Fatalf("identity %+v, error %v", identity, err)
	}
	if _, err := runner.Authenticate(ctx, issuer, audience, mint(map[string]any{"job_project_id": 101}, key)); err != nil || keyRequests != 1 {
		t.Fatalf("numeric claims/key reuse: key requests %d, error %v", keyRequests, err)
	}
	for _, tc := range []struct {
		name   string
		claims map[string]any
	}{
		{"wrong audience", map[string]any{"aud": "unrelated"}},
		{"different issuer", map[string]any{"iss": "https://elsewhere.example.test"}},
		{"expired", map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}},
		{"future within verifier leeway", map[string]any{"nbf": time.Now().Add(time.Minute).Unix()}},
		{"missing job project", map[string]any{"job_project_id": nil}},
		{"tag instead of branch", map[string]any{"ref_type": "tag"}},
		{"inconsistent full ref", map[string]any{"ref_path": "refs/heads/other"}},
		{"missing deployment environment", map[string]any{"environment": nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := runner.Authenticate(ctx, issuer, audience, mint(tc.claims, key)); err == nil {
				t.Fatal("invalid job identity was accepted")
			}
		})
	}
	unsigned := mint(nil, key)
	cut := strings.LastIndex(unsigned, ".") + 1
	if _, err := runner.Authenticate(ctx, issuer, audience, unsigned[:cut]+base64URL.EncodeToString(make([]byte, key.Size()))); err == nil {
		t.Fatal("invalid signature was accepted")
	}

	repo := domain.RepositoryID{Provider: "gitlab", Instance: "gitlab-1", ProjectID: projectID}
	for _, tc := range []struct {
		name, job, pipeline string
		status              int
		match               bool
	}{
		{"matching deploy job", "deploy_sit", pipelineID, http.StatusOK, true},
		{"different deploy job", "build", pipelineID, http.StatusOK, false},
		{"different pipeline", "deploy_sit", "999", http.StatusOK, false},
		{"job not visible", "deploy_sit", pipelineID, http.StatusNotFound, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jobPipeline, jobStatus = tc.pipeline, tc.status
			match, err := runner.MatchesJob(ctx, repo, issuer, identity, tc.job)
			if err != nil || match != tc.match {
				t.Fatalf("job matched %v, error %v", match, err)
			}
		})
	}
}
