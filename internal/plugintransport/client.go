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
	"sync"
	"time"

	"husky/internal/pluginrunner"
)

// Lease timing shared with the worker. The worker grants leaseTTL from DB time;
// the Runner stops trusting a lease safetyMargin before either bound.
const (
	leaseTTL     = 60 * time.Second
	safetyMargin = 10 * time.Second
	requestLimit = 5 * time.Second
	maxBackoff   = 4 * time.Second
)

// Client processes one lease at a time. Capacity bounds in-plan concurrency.
type Client struct {
	WorkerURL     string
	TLS           TLSFiles
	Claim         ClaimRequest
	BaseDir       string
	RegistryHosts []string // exact host[:port] allowlist, empty disables pulls
	// Executor replaces image preparation and Docker in tests. Nil uses Docker.
	Executor Executor
	// RenewEvery overrides the 15 second renewal period in tests.
	RenewEvery time.Duration
	// MaxClockSkew bounds the difference between the worker's expiresAt and
	// the local estimate; a larger skew refuses the job. Default 15s.
	MaxClockSkew time.Duration
}

// Executor prepares and runs one leased plan on this host. Run must call gate
// before starting each step; gate blocks while the lease is unconfirmed and
// fails once the lease is lost.
type Executor interface {
	Prepare(context.Context, Job) error
	Run(ctx context.Context, plan pluginrunner.Plan, proxy *pluginrunner.Proxy, gate func(context.Context) error) (pluginrunner.Result, error)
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
		sent := time.Now()
		err = p.post(ctx, "/claims", c.Claim, &job)
		if err == nil {
			if err = p.process(ctx, job, sent); err == nil {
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

var (
	empty = errors.New("no work")
	// errTransient covers network failures, timeouts and 503: the operation may
	// be retried with identical content inside the lease safety window.
	errTransient = errors.New("worker temporarily unreachable")
)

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
		return errTransient
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusServiceUnavailable {
		return errTransient
	}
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

// lease tracks the local safety deadline on the monotonic clock and whether
// the last renewal was confirmed. While unconfirmed no new step or delivery
// starts; at the deadline the plan is canceled.
type lease struct {
	Lease
	mu     sync.Mutex
	safe   time.Time
	online bool
	wake   chan struct{}
	// reporting is set once the report is sent. The worker then refuses
	// renewals for a committed result; that must not cancel the confirming
	// resend, which stays bounded by the safety deadline.
	reporting bool
}

func (l *lease) report() {
	l.mu.Lock()
	l.reporting = true
	l.mu.Unlock()
}

func (l *lease) isReporting() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.reporting
}

// deadline converts a confirmed expiry into a local bound: the earlier of
// send time + TTL and the worker's expiresAt, both minus the safety margin.
func deadline(sent time.Time, expires time.Time) time.Time {
	byWorker := time.Now().Add(time.Until(expires) - safetyMargin)
	bySend := sent.Add(leaseTTL - safetyMargin)
	if byWorker.Before(bySend) {
		return byWorker
	}
	return bySend
}

func newLease(l Lease, sent, expires time.Time) *lease {
	return &lease{Lease: l, safe: deadline(sent, expires), online: true, wake: make(chan struct{})}
}

func (l *lease) confirm(sent, expires time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if next := deadline(sent, expires); next.After(l.safe) {
		l.safe = next
	}
	if !l.online {
		l.online = true
		close(l.wake)
	}
}

func (l *lease) offline() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.online {
		l.online = false
		l.wake = make(chan struct{})
	}
}

func (l *lease) state() (time.Time, bool, chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.safe, l.online, l.wake
}

// gate blocks new work until the lease is confirmed again.
func (l *lease) gate(ctx context.Context) error {
	for {
		_, online, wake := l.state()
		if online {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
		}
	}
}

// retry sends one request with identical content until it is confirmed, a
// definite rejection arrives, or the safety deadline passes. Each request is
// bounded by requestLimit and the deadline; backoff is 1, 2, 4, 4... seconds.
func (p poller) retry(ctx context.Context, l *lease, send func(context.Context) error) error {
	backoff := time.Second
	for {
		safe, _, _ := l.state()
		left := time.Until(safe)
		if left <= 0 {
			return context.DeadlineExceeded
		}
		req, cancel := context.WithTimeout(ctx, min(requestLimit, left))
		err := send(req)
		cancel()
		if err == nil || !errors.Is(err, errTransient) || ctx.Err() != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		l.offline()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(backoff, time.Until(safe))):
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

func (p poller) renewEvery() time.Duration {
	if p.RenewEvery > 0 {
		return p.RenewEvery
	}
	return 15 * time.Second
}

// renew keeps the lease alive. Renewals are serialized in this goroutine, so
// a late response can never extend a newer bound, and a retry never extends
// the deadline by itself. Any definite rejection or the deadline cancels.
func (p poller) renew(ctx context.Context, cancel context.CancelFunc, l *lease) {
	defer func() {
		if !l.isReporting() || ctx.Err() != nil {
			cancel()
		}
	}()
	for ctx.Err() == nil {
		safe, _, _ := l.state()
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(p.renewEvery(), max(0, time.Until(safe)/2))):
		}
		err := p.retry(ctx, l, func(req context.Context) error {
			var next renewal
			sent := time.Now()
			if err := p.post(req, "/attempts/"+l.AttemptID+"/heartbeat", message{Lease: l.Lease}, &next); err != nil {
				return err
			}
			if !next.ExpiresAt.After(time.Now()) {
				return rejected
			}
			l.confirm(sent, next.ExpiresAt)
			return nil
		})
		if err != nil {
			return
		}
	}
}

func (p poller) process(parent context.Context, j Job, sent time.Time) error {
	if !segment.MatchString(j.AttemptID) || j.LeaseGeneration < 1 || j.Plan.AttemptID != j.AttemptID || !j.ExpiresAt.After(time.Now()) {
		return rejected
	}
	skew := p.MaxClockSkew
	if skew <= 0 {
		skew = 15 * time.Second
	}
	if d := j.ExpiresAt.Sub(sent.Add(leaseTTL)); d > skew || d < -skew {
		return rejected // the worker clock disagrees beyond the deployment tolerance
	}
	l := newLease(j.Lease, sent, j.ExpiresAt)
	if !time.Now().Before(l.safe) {
		return rejected
	}
	ctx, cancel := context.WithCancel(parent)
	stopped := make(chan struct{})
	go func() { defer close(stopped); p.renew(ctx, cancel, l) }()
	defer func() { cancel(); <-stopped }()
	path := "/attempts/" + j.AttemptID + "/"
	// Deliveries are never retried by the Runner: the worker owns the receipt.
	proxy := &pluginrunner.Proxy{Forward: func(ctx context.Context, d pluginrunner.Delivery) (pluginrunner.Receipt, error) {
		if err := l.gate(ctx); err != nil {
			return pluginrunner.Receipt{}, err
		}
		var r pluginrunner.Receipt
		err := p.post(ctx, path+"deliver", message{Lease: j.Lease, Delivery: &d}, &r)
		return r, err
	}}
	exec := p.Executor
	if exec == nil {
		exec = dockerExecutor{p.Client}
	}
	report := Report{Result: pluginrunner.Result{Execution: "failed"}}
	if exec.Prepare(ctx, j) != nil {
		report.Failure = "image_unavailable"
	} else {
		// Start only after the worker confirms running; a lost ack is resent.
		if err := p.retry(ctx, l, func(req context.Context) error {
			return p.post(req, path+"started", message{Lease: j.Lease}, nil)
		}); err != nil {
			return err
		}
		result, err := exec.Run(ctx, j.Plan, proxy, l.gate)
		if err != nil {
			report.Failure = "invalid_manifest"
		} else {
			report.Result = result
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// The identical report is resent until confirmed; the worker replays it.
	l.report()
	return p.retry(ctx, l, func(req context.Context) error {
		return p.post(req, path+"complete", message{Lease: j.Lease, Report: &report}, nil)
	})
}

type dockerExecutor struct{ c Client }

func (d dockerExecutor) Prepare(ctx context.Context, j Job) error {
	return prepare(ctx, d.c.BaseDir, j, d.c.RegistryHosts)
}

func (d dockerExecutor) Run(ctx context.Context, plan pluginrunner.Plan, proxy *pluginrunner.Proxy, gate func(context.Context) error) (pluginrunner.Result, error) {
	return pluginrunner.Docker{BaseDir: d.c.BaseDir, Reserve: pluginrunner.ReserveTmpfs, Proxy: proxy, Parallelism: d.c.Claim.Capacity, Gate: gate}.Run(ctx, plan)
}
