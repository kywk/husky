package webhooks

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fixtureHost = "hooks.example.test"
const fixtureKeyRef = "ref:qa-webhook-key"
const fixtureIP = "93.184.216.34"

func fixturePolicy(t *testing.T) (outboundPolicy, []byte) {
	t.Helper()
	dir := t.TempDir()
	key := bytes.Repeat([]byte{0x53}, 32)
	if err := os.WriteFile(filepath.Join(dir, "qa-webhook-key"), key, 0o600); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{
		"HUSKY_WEBHOOK_ALLOWED_HOSTS":   fixtureHost + ", other.example.test:8443",
		"HUSKY_WEBHOOK_SIGNING_KEY_DIR": dir,
	}
	policy, err := readPolicy(func(key string) string { return values[key] })
	if err != nil {
		t.Fatal(err)
	}
	policy.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if !strings.HasSuffix(host, ".") {
			return nil, fmt.Errorf("expected an absolute DNS name")
		}
		return []netip.Addr{netip.MustParseAddr(fixtureIP)}, nil
	}
	return policy, key
}

func TestWebhookDestinationAndReferencePolicy(t *testing.T) {
	p, _ := fixturePolicy(t)
	for _, raw := range []string{
		"http://hooks.example.test/a",
		"https://name:password@hooks.example.test/a",
		"https://hooks.example.test:8443/a",
		"https://hooks.example.test.evil.test/a",
		"https://127.0.0.1/",
		"https://[::1]/",
		"https://hooks.example.test/a#fragment",
	} {
		if _, _, _, err := p.destination(raw); !errors.Is(err, errDestination) {
			t.Errorf("disallowed destination accepted: %s", raw)
		}
	}
	for _, raw := range []string{"https://Hooks.Example.Test:443/a", "https://other.example.test:8443/a"} {
		if _, _, _, err := p.destination(raw); err != nil {
			t.Errorf("allowed destination rejected: %s: %v", raw, err)
		}
	}
	for _, ip := range []string{"0.2.3.4", "10.0.0.1", "100.64.0.1", "127.0.0.1", "169.254.169.254",
		"192.0.0.1", "198.18.0.1", "224.3.2.1", "255.255.255.255", "fe80::2", "fc00::1", "2002:a9fe:a9fe::1", "::ffff:127.0.0.1"} {
		if p.permits(netip.MustParseAddr(ip).Unmap()) {
			t.Errorf("non-public address allowed: %s", ip)
		}
	}
	p.ranges = []netip.Prefix{netip.MustParsePrefix("93.184.216.0/24")}
	if !p.permits(netip.MustParseAddr(fixtureIP)) || p.permits(netip.MustParseAddr("93.184.217.1")) {
		t.Fatal("CIDR allowlist did not narrow the public address set")
	}
	if !p.keyConfigured(fixtureKeyRef) || p.keyConfigured("ref:../qa-webhook-key") {
		t.Fatal("unexpected signing reference validation")
	}
	external := filepath.Join(t.TempDir(), "outside-key")
	if err := os.WriteFile(external, bytes.Repeat([]byte{1}, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(p.keyDir, "escaped")); err != nil {
		t.Fatal(err)
	}
	if p.keyConfigured("ref:escaped") {
		t.Fatal("accepted a signing key outside the mounted directory")
	}
}

func receiverCertificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{fixtureHost},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, roots
}

func TestWebhookHTTPSDeliverySignsPersistedBytesAndRevalidatesDNS(t *testing.T) {
	policy, key := fixturePolicy(t)
	cert, roots := receiverCertificate(t)
	type received struct {
		sni, method, host string
		header            http.Header
		body              []byte
		err               error
	}
	requests := make(chan received, 1)
	addresses := make(chan string, 2)
	lookups := make(chan string, 2)
	t.Setenv("HTTPS_PROXY", "https://proxy.example.test:8443")
	policy.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		lookups <- host
		ips := []netip.Addr{netip.MustParseAddr(fixtureIP)}
		if len(lookups) == 2 {
			ips = append(ips, netip.MustParseAddr("10.0.0.7"))
		}
		return ips, nil
	}
	transport := policy.transport(func(_ context.Context, _, addr string) (net.Conn, error) {
		addresses <- addr
		client, receiver := net.Pipe()
		go func() {
			defer receiver.Close()
			conn := tls.Server(receiver, &tls.Config{Certificates: []tls.Certificate{cert}})
			req, err := http.ReadRequest(bufio.NewReader(conn))
			if err != nil {
				requests <- received{err: err}
				return
			}
			body, err := io.ReadAll(req.Body)
			_ = req.Body.Close()
			requests <- received{conn.ConnectionState().ServerName, req.Method, req.Host, req.Header, body, err}
			_, _ = io.WriteString(conn, "HTTP/1.1 307 Temporary Redirect\r\nLocation: https://other.example.test:8443/\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		}()
		return client, nil
	})
	transport.TLSClientConfig = &tls.Config{RootCAs: roots}

	job := deliveryJob{id: "delivery-1", eventID: "event-1", url: "https://" + fixtureHost + "/release",
		keyRef: fixtureKeyRef, payload: []byte(`{"schemaVersion": 1, "eventId": "event-1"}`)}
	got := send(t.Context(), policy, transport, job)
	if got.code != "redirect_rejected" || got.retry || got.httpStatus == nil || *got.httpStatus != 307 {
		t.Fatalf("unexpected redirect outcome %+v", got)
	}
	if got := send(t.Context(), policy, transport, job); got.code != "destination_rejected" || got.retry {
		t.Fatalf("second connection did not reject mixed public/private DNS answers: %+v", got)
	}
	req := <-requests
	if req.err != nil || req.method != "POST" || req.host != fixtureHost || req.sni != fixtureHost || !bytes.Equal(req.body, job.payload) {
		t.Fatalf("unexpected TLS request: %+v", req)
	}
	if len(addresses) != 1 || <-addresses != fixtureIP+":443" || len(lookups) != 2 ||
		<-lookups != fixtureHost+"." || <-lookups != fixtureHost+"." {
		t.Fatal("expected two DNS validations and one direct connection to the approved address")
	}
	mac := hmac.New(sha256.New, key)
	timestamp := req.header.Get("X-Husky-Timestamp")
	_, _ = fmt.Fprint(mac, timestamp, ".", string(req.body))
	if timestamp == "" || req.header.Get("X-Husky-Signature") != "v1="+hex.EncodeToString(mac.Sum(nil)) ||
		req.header.Get("X-Husky-Event-Id") != job.eventID || req.header.Get("X-Husky-Delivery-Id") != job.id {
		t.Fatal("receiver could not verify the persisted payload and identifiers")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestWebhookResponseClassification(t *testing.T) {
	policy, _ := fixturePolicy(t)
	job := deliveryJob{url: "https://" + fixtureHost + "/release", keyRef: fixtureKeyRef}
	for _, tc := range []struct {
		status int
		err    error
		code   string
		retry  bool
	}{
		{http.StatusNoContent, nil, "", false},
		{http.StatusBadRequest, nil, "http_status", false},
		{http.StatusRequestTimeout, nil, "http_status", true},
		{http.StatusTooManyRequests, nil, "http_status", true},
		{http.StatusServiceUnavailable, nil, "http_status", true},
		{0, context.DeadlineExceeded, "timeout", true},
		{0, errDNS, "dns_error", true},
		{0, &tls.CertificateVerificationError{}, "tls_verification_failed", false},
	} {
		transport := roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Body: http.NoBody}, tc.err
		})
		out := send(t.Context(), policy, transport, job)
		if out.code != tc.code || out.retry != tc.retry {
			t.Errorf("status %d: got code %q retry %v, want %q %v", tc.status, out.code, out.retry, tc.code, tc.retry)
		}
	}
}

func TestWebhookDialSharesDeadlineAcrossAddresses(t *testing.T) {
	policy, _ := fixturePolicy(t)
	policy.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(fixtureIP), netip.MustParseAddr("93.184.216.35")}, nil
	}
	var deadlines []time.Time
	unavailable := errors.New("route unavailable")
	transport := policy.transport(func(ctx context.Context, _, _ string) (net.Conn, error) {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Error("dial has no deadline")
		}
		deadlines = append(deadlines, deadline)
		return nil, unavailable
	})
	_, err := transport.DialContext(context.Background(), "tcp", fixtureHost+":443")
	if !errors.Is(err, unavailable) || len(deadlines) != 2 || !deadlines[0].Before(deadlines[1]) {
		t.Fatalf("unexpected fallback deadlines %v, error %v", deadlines, err)
	}
}
