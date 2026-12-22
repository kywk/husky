package plugintransport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"time"

	"husky/internal/pluginrunner"
)

// Client processes one lease at a time. Capacity bounds in-plan concurrency.
type Client struct {
	WorkerURL     string
	TLS           TLSFiles
	Claim         ClaimRequest
	BaseDir       string
	RegistryHosts []string // exact host[:port] allowlist, empty disables pulls
}

type poller struct {
	Client
	http *http.Client
}

func (c Client) Run(ctx context.Context) error {
	u, err := url.Parse(c.WorkerURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || !filepath.IsAbs(c.BaseDir) || c.Claim.Capacity < 1 || c.Claim.Capacity > 32 || c.Claim.PoolID == "" || c.Claim.Platform == "" {
		return rejected
	}
	cfg, err := c.TLS.config(false)
	if err != nil {
		return err
	}
	transport := &http.Transport{TLSClientConfig: cfg, DisableCompression: true, TLSHandshakeTimeout: 5 * time.Second, MaxResponseHeaderBytes: 16384}
	defer transport.CloseIdleConnections()
	p := poller{c, &http.Client{Transport: transport, Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	for ctx.Err() == nil {
		var job Job
		err = p.post(ctx, "/claims", c.Claim, &job)
		if err == nil {
			if err = p.process(ctx, job); err == nil {
				continue
			}
		}
		delay := 3 * time.Second
		if !errors.Is(err, empty) {
			delay = 10 * time.Second
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
	}
	return nil
}

var empty = errors.New("no work")

func (p poller) post(ctx context.Context, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil || len(body) > maxPayload {
		return rejected
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.WorkerURL+prefix+path, bytes.NewReader(body))
	if err != nil {
		return rejected
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.http.Do(req)
	if err != nil {
		return rejected
	}
	defer resp.Body.Close()
	if resp.StatusCode == 204 {
		if out == nil {
			return nil
		}
		if path == "/claims" {
			return empty
		}
	}
	if resp.StatusCode != 200 || out == nil {
		return rejected
	}
	reader := &io.LimitedReader{R: resp.Body, N: maxPayload + 1}
	if decode(reader, out) != nil || reader.N == 0 {
		return rejected
	}
	return nil
}

// The previous lease deadline bounds even a stalled heartbeat. Any renewal
// failure cancels preparation, Docker and worker calls, without local retries.
func (p poller) renew(ctx context.Context, cancel context.CancelFunc, lease Lease, until time.Time) {
	defer cancel()
	for ctx.Err() == nil {
		left := time.Until(until)
		if left <= 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(15*time.Second, left/4)):
		}
		var next renewal
		beat, done := context.WithDeadline(ctx, until)
		err := p.post(beat, "/attempts/"+lease.AttemptID+"/heartbeat", message{Lease: lease}, &next)
		done()
		if err != nil || !time.Now().Before(until) || !next.ExpiresAt.After(time.Now()) {
			return
		}
		until = next.ExpiresAt
	}
}

func (p poller) process(parent context.Context, j Job) error {
	if !segment.MatchString(j.AttemptID) || j.LeaseGeneration < 1 || j.Plan.AttemptID != j.AttemptID || !j.ExpiresAt.After(time.Now()) {
		return rejected
	}
	ctx, cancel := context.WithCancel(parent)
	stopped := make(chan struct{})
	go func() { defer close(stopped); p.renew(ctx, cancel, j.Lease, j.ExpiresAt) }()
	defer func() { cancel(); <-stopped }()
	path := "/attempts/" + j.AttemptID + "/"
	proxy := &pluginrunner.Proxy{Forward: func(ctx context.Context, d pluginrunner.Delivery) (pluginrunner.Receipt, error) {
		var r pluginrunner.Receipt
		err := p.post(ctx, path+"deliver", message{Lease: j.Lease, Delivery: &d}, &r)
		return r, err
	}}
	runner := pluginrunner.Docker{BaseDir: p.BaseDir, Reserve: pluginrunner.ReserveTmpfs, Proxy: proxy, Parallelism: p.Claim.Capacity}
	report := Report{Result: pluginrunner.Result{Execution: "failed"}}
	if prepare(ctx, p.BaseDir, j, p.RegistryHosts) != nil {
		report.Failure = "image_unavailable"
	} else {
		if err := p.post(ctx, path+"started", message{Lease: j.Lease}, nil); err != nil {
			return err
		}
		result, err := runner.Run(ctx, j.Plan)
		if err != nil {
			report.Failure = "invalid_manifest"
		} else {
			report.Result = result
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return p.post(ctx, path+"complete", message{Lease: j.Lease, Report: &report}, nil)
}
