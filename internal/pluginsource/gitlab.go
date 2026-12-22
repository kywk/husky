package pluginsource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type project struct {
	base, token string
}

func (r Reader) gitlab(ctx context.Context, x record) (project, error) {
	c, err := r.DB.ConnectionByID(ctx, x.connection)
	if err != nil || c.Instance != x.instance {
		return project{}, ErrEvidence
	}
	a, err := r.DB.ResolveGitLabAccess(ctx, c)
	if err != nil {
		return project{}, ErrEvidence
	}
	return project{strings.TrimRight(c.BaseURL, "/") + "/api/v4/projects/" + x.project, a.Token}, nil
}

var client = http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (g project) get(ctx context.Context, path string, limit int64) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.base+path, nil)
	if err != nil {
		return nil, nil, ErrEvidence
	}
	if g.token != "" {
		req.Header.Set("PRIVATE-TOKEN", g.token)
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, nil, errors.New("GitLab read failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("GitLab read: HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, nil, ErrEvidence
	}
	return b, res.Header, nil
}

type pipeline struct {
	ID               json.Number
	Project          json.Number `json:"project_id"`
	SHA, Ref, Status string
	Finished         time.Time `json:"finished_at"`
}

func (p pipeline) matches(x record) bool {
	return p.ID.String() == x.PipelineID && p.Project.String() == x.project && p.SHA == x.SHA && strings.TrimPrefix(p.Ref, "refs/heads/") == strings.TrimPrefix(x.ref, "refs/heads/")
}

func (g project) pipeline(ctx context.Context, x record) (Event, error) {
	b, _, err := g.get(ctx, "/pipelines/"+x.PipelineID, 1<<20)
	if err != nil {
		return Event{}, err
	}
	var p pipeline
	if json.Unmarshal(b, &p) != nil || !p.matches(x) {
		return Event{}, ErrEvidence
	}
	e := x.Event
	switch p.Status {
	case "success":
		e.Kind = "pipeline.succeeded"
	case "failed":
		e.Kind = "pipeline.failed"
	case "canceled":
		e.Kind = "pipeline.canceled"
	default:
		return Event{}, nil
	}
	if p.Finished.IsZero() {
		return Event{}, ErrEvidence
	}
	// CI follows the candidate stage, even when the dispatch targets another stage.
	e.StageID = x.origin
	e.At = p.Finished
	e.Key = strings.Join([]string{e.Kind, x.instance, x.project, e.PipelineID, x.AttemptID, e.At.UTC().Format(time.RFC3339Nano)}, "/")
	return e, nil
}

// GitLab can omit pagination headers. A full page requires another read.
func pages[T any](ctx context.Context, g project, path string) ([]T, error) {
	var out []T
	for i := 1; i <= 200; i++ {
		b, h, err := g.get(ctx, path+"&per_page=100&page="+strconv.Itoa(i), 8<<20)
		if err != nil {
			return nil, err
		}
		var items []T
		if json.Unmarshal(b, &items) != nil || items == nil || len(items) > 100 {
			return nil, ErrEvidence
		}
		out = append(out, items...)
		next := h.Get("X-Next-Page")
		if next == "" && len(items) < 100 {
			return out, nil
		}
		if next != "" && next != strconv.Itoa(i+1) {
			return nil, ErrEvidence
		}
	}
	return nil, ErrEvidence
}

type job struct {
	ID           json.Number
	Name, Status string
	Pipeline     pipeline
	Commit       struct{ ID string }
	Expires      *time.Time `json:"artifacts_expire_at"`
}

func (g project) finalJob(ctx context.Context, x record, name string) (job, error) {
	jobs, err := pages[job](ctx, g, "/pipelines/"+x.PipelineID+"/jobs?include_retried=true")
	if err != nil {
		return job{}, err
	}
	var found job
	for _, j := range jobs {
		if j.Name != name {
			continue
		}
		if found.Name != "" || name == "" || !positive.MatchString(j.ID.String()) || j.Status != "success" || !j.Pipeline.matches(x) || j.Commit.ID != x.SHA {
			return job{}, ErrEvidence
		}
		found = j
	}
	if found.Name == "" || name == "" {
		return job{}, ErrEvidence
	}
	return found, nil
}

func (g project) artifact(ctx context.Context, j job, path string, limit int64) ([]byte, error) {
	if j.Expires != nil && !j.Expires.After(time.Now()) {
		return nil, ErrEvidence
	}
	parts := strings.Split(path, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	b, _, err := g.get(ctx, "/jobs/"+j.ID.String()+"/artifacts/"+strings.Join(parts, "/"), limit)
	return b, err
}
