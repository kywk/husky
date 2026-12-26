package plugintransport

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"husky/internal/pluginrunner"
)

type stub struct {
	id      string
	calls   atomic.Int32
	reports chan Report
}

func (s *stub) Claim(_ context.Context, id string, q ClaimRequest) (*Job, error) {
	if id != s.id || q.PoolID != "pool" {
		return nil, rejected
	}
	s.calls.Add(1)
	return &Job{Lease: Lease{"attempt", 1}, ExpiresAt: time.Now().Add(time.Minute), Plan: pluginrunner.Plan{AttemptID: "attempt", Groups: [][]pluginrunner.Step{{{ID: "disabled"}}}}}, nil
}
func (s *stub) Heartbeat(_ context.Context, _ string, l Lease) (time.Time, error) {
	if l.LeaseGeneration != 1 {
		return time.Time{}, rejected
	}
	return time.Now().Add(time.Minute), nil
}
func (s *stub) Started(context.Context, string, Lease) error { s.calls.Add(1); return nil }
func (s *stub) Complete(_ context.Context, _ string, _ Lease, r Report) error {
	s.reports <- r
	return nil
}
func (s *stub) Deliver(_ context.Context, _ string, _ Lease, d pluginrunner.Delivery) (pluginrunner.Receipt, error) {
	proxy := pluginrunner.Proxy{
		Claim:     func(context.Context, string, pluginrunner.Delivery) (string, error) { return "succeeded", nil },
		Authorize: func(context.Context, pluginrunner.Delivery) (pluginrunner.Endpoint, error) { panic("duplicate send") },
		Finish:    func(context.Context, pluginrunner.Receipt) error { return nil },
	}
	return proxy.Send(context.Background(), d), nil
}

func testTLS(t *testing.T) (TLSFiles, string) {
	dir := t.TempDir()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	write := func(kind string, data []byte) string {
		path := filepath.Join(dir, kind)
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: data}), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	crt := write("CERTIFICATE", der)
	return TLSFiles{crt, write("PRIVATE KEY", priv), crt}, hash(der)
}

func TestMachineAPI(t *testing.T) {
	files, id := testTLS(t)
	b := &stub{id: id, reports: make(chan Report, 1)}
	server := httptest.NewUnstartedServer(Handler(b))
	var err error
	server.TLS, err = files.config(true)
	if err != nil {
		t.Fatal(err)
	}
	server.StartTLS()
	defer server.Close()
	cfg, err := files.config(false)
	if err != nil {
		t.Fatal(err)
	}
	client := func(auth bool) *http.Client {
		c := cfg.Clone()
		if !auth {
			c.Certificates = nil
		}
		return &http.Client{Transport: &http.Transport{TLSClientConfig: c}, Timeout: 2 * time.Second}
	}
	p := poller{Client{WorkerURL: server.URL, BaseDir: t.TempDir(), Claim: ClaimRequest{"pool", "linux/amd64", 1}}, client(false)}
	ctx := t.Context()
	var j Job
	if p.post(ctx, "/claims", p.Claim, &j) == nil || b.calls.Load() != 0 {
		t.Fatal("missing client cert accepted")
	}
	p.http = client(true)
	defer p.http.CloseIdleConnections()
	if err := p.post(ctx, "/claims", p.Claim, &j); err != nil {
		t.Fatal(err)
	}
	if err := p.process(ctx, j, time.Now()); err != nil {
		t.Fatal(err)
	}
	if r := <-b.reports; r.Result.Execution != "skipped" || b.calls.Load() != 2 {
		t.Fatal(r)
	}
	path := "/attempts/attempt/"
	if p.post(ctx, path+"heartbeat", message{Lease: j.Lease}, &renewal{}) != nil {
		t.Fatal("renewal")
	}
	if p.post(ctx, path+"started", message{Lease: Lease{"other", 1}}, nil) == nil {
		t.Fatal("attempt mismatch")
	}
	bad := Report{Result: pluginrunner.Result{Steps: []pluginrunner.StepResult{{Outputs: map[string]pluginrunner.File{"a": {Digest: "wrong"}}}}}}
	if p.post(ctx, path+"complete", message{Lease: j.Lease, Report: &bad}, nil) == nil {
		t.Fatal("bad output digest")
	}
	d := pluginrunner.Delivery{AttemptID: "attempt", StepID: "step"}
	proxy := pluginrunner.Proxy{Forward: func(ctx context.Context, d pluginrunner.Delivery) (pluginrunner.Receipt, error) {
		var receipt pluginrunner.Receipt
		err := p.post(ctx, path+"deliver", message{Lease: j.Lease, Delivery: &d}, &receipt)
		return receipt, err
	}}
	if proxy.Send(ctx, d).Status != "succeeded" {
		t.Fatal("worker receipt")
	}
	d.AttemptID = "other"
	if proxy.Send(ctx, d).Status != "unknown" {
		t.Fatal("failed forward")
	}
	leaseCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go p.renew(leaseCtx, cancel, newLease(Lease{"attempt", 2}, time.Now(), time.Now().Add(safetyMargin+400*time.Millisecond)))
	select {
	case <-leaseCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("stale lease still running")
	}
}

func TestApprovedImages(t *testing.T) {
	dir := t.TempDir()
	id := "sha256:" + strings.Repeat("a", 64)
	pin := "registry.example.com/team/tool@" + id
	script := `#!/bin/sh
shift 2
case "$1" in
 load) [ "$(cat)" = trusted ] ;;
 pull) [ "$3" = "` + pin + `" ] ;;
 image) echo "` + id + `" ;;
 *) exit 1 ;;
esac`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	save := []byte("trusted")
	hosts := []string{"registry.example.com"}
	job := Job{Plan: pluginrunner.Plan{Groups: [][]pluginrunner.Step{{{Enabled: true, Image: id}, {Enabled: true, Image: pin}}}}, Images: []Image{{id, true, save, hash(save)}, {Reference: pin, Approved: true}}}
	if err := prepare(t.Context(), dir, job, hosts); err != nil {
		t.Fatal(err)
	}
	deny := func(hosts []string) {
		t.Helper()
		if !errors.Is(checkImages(job, hosts), rejected) {
			t.Fatal("accepted unsafe image")
		}
	}
	deny(nil)
	job.Images[0].Approved = false
	deny(hosts)
	job.Images[0].Approved = true
	job.Images[0].SaveDigest = "bad"
	deny(hosts)
	job.Images[0].SaveDigest = hash(save)
	for _, ref := range []string{"registry.example.com/team/tool:latest", "registry.example.com/team/tool:v1@" + id, "--privileged"} {
		job.Images[1].Reference = ref
		job.Plan.Groups[0][1].Image = ref
		deny(hosts)
	}
}

// HA-AC04/05: with the worker unreachable the Runner retries with backoff,
// blocks new steps and deliveries, and cancels at the local safety deadline
// without extending it. A reconnect before the deadline resumes work.
func TestLeaseReconnectBounded(t *testing.T) {
	files, _ := testTLS(t)
	cfg, err := files.config(false)
	if err != nil {
		t.Fatal(err)
	}
	unreachable := httptest.NewUnstartedServer(nil)
	url := "https://" + unreachable.Listener.Addr().String()
	unreachable.Listener.Close()
	p := poller{Client{WorkerURL: url, RenewEvery: 50 * time.Millisecond}, &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: time.Second}}
	l := newLease(Lease{"attempt", 1}, time.Now(), time.Now().Add(safetyMargin+1500*time.Millisecond))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	start := time.Now()
	done := make(chan struct{})
	go func() { defer close(done); p.renew(ctx, cancel, l) }()
	time.Sleep(300 * time.Millisecond)
	if _, online, _ := l.state(); online {
		t.Fatal("lease still confirmed while the worker is unreachable")
	}
	gated := make(chan error, 1)
	go func() { gated <- l.gate(ctx) }()
	select {
	case <-gated:
		t.Fatal("gate let a new step start while offline")
	case <-time.After(200 * time.Millisecond):
	}
	<-done
	if took := time.Since(start); took > 2500*time.Millisecond || ctx.Err() == nil {
		t.Fatalf("not canceled at the safety deadline (took %s)", took)
	}
	if err := <-gated; err == nil {
		t.Fatal("gate opened after the lease was lost")
	}

	// Reconnect inside the window reopens the gate.
	l = newLease(Lease{"attempt", 1}, time.Now(), time.Now().Add(time.Minute))
	l.offline()
	go func() { time.Sleep(100 * time.Millisecond); l.confirm(time.Now(), time.Now().Add(time.Minute)) }()
	if err := l.gate(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestClaimRejectsExpiredOrSkewedLease(t *testing.T) {
	p := poller{Client: Client{BaseDir: t.TempDir()}}
	plan := pluginrunner.Plan{AttemptID: "attempt"}
	now := time.Now()
	for name, expires := range map[string]time.Time{
		"expired":     now.Add(-time.Second),
		"clock ahead": now.Add(leaseTTL + time.Minute),
		"clock back":  now.Add(leaseTTL - 40*time.Second),
	} {
		if err := p.process(t.Context(), Job{Lease: Lease{"attempt", 1}, ExpiresAt: expires, Plan: plan}, now); !errors.Is(err, rejected) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
