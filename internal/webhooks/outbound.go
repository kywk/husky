package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const sendTimeout = 10 * time.Second

var (
	errDestination = errors.New("webhook destination rejected")
	errReference   = errors.New("webhook reference unavailable")
	errDNS         = errors.New("webhook DNS lookup failed")
	hostLabel      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	keyReference   = regexp.MustCompile(`^ref:([a-zA-Z0-9][a-zA-Z0-9_.-]{0,127})$`)
)

type outboundPolicy struct {
	hosts  map[string]bool
	ranges []netip.Prefix
	keyDir string
	paused bool
	lookup func(context.Context, string, string) ([]netip.Addr, error)
}

func readPolicy(env func(string) string) (outboundPolicy, error) {
	p := outboundPolicy{
		hosts:  make(map[string]bool),
		keyDir: strings.TrimSpace(env("HUSKY_WEBHOOK_SIGNING_KEY_DIR")),
		lookup: net.DefaultResolver.LookupNetIP,
	}
	for entry := range strings.SplitSeq(env("HUSKY_WEBHOOK_ALLOWED_HOSTS"), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.ContainsAny(entry, "/?#") {
			return p, errors.New("invalid HUSKY_WEBHOOK_ALLOWED_HOSTS entry")
		}
		_, host, port, err := parseDestination("https://" + entry)
		if err != nil {
			return p, errors.New("invalid HUSKY_WEBHOOK_ALLOWED_HOSTS entry")
		}
		p.hosts[net.JoinHostPort(host, port)] = true
	}
	for entry := range strings.SplitSeq(env("HUSKY_WEBHOOK_ALLOWED_CIDRS"), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		subnet, err := netip.ParsePrefix(entry)
		if err != nil || subnet.Addr().Is4In6() {
			return p, errors.New("invalid HUSKY_WEBHOOK_ALLOWED_CIDRS entry")
		}
		p.ranges = append(p.ranges, subnet.Masked())
	}
	if raw := env("HUSKY_WEBHOOK_PAUSED"); raw != "" {
		paused, err := strconv.ParseBool(raw)
		if err != nil {
			return p, errors.New("invalid HUSKY_WEBHOOK_PAUSED")
		}
		p.paused = paused
	}
	return p, nil
}

func parseDestination(raw string) (*url.URL, string, string, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || strings.ContainsAny(raw, "#\\") ||
		strings.ContainsFunc(raw, unicode.IsSpace) || u.Scheme != "https" || u.User != nil {
		return nil, "", "", errDestination
	}
	host := strings.ToLower(u.Hostname())
	if _, err := netip.ParseAddr(host); err == nil || len(host) > 253 || !strings.Contains(host, ".") {
		return nil, "", "", errDestination
	}
	for label := range strings.SplitSeq(host, ".") {
		if !hostLabel.MatchString(label) {
			return nil, "", "", errDestination
		}
	}
	port := u.Port()
	if port == "" && !strings.HasSuffix(u.Host, ":") {
		port = "443"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return nil, "", "", errDestination
	}
	return u, host, port, nil
}

func (p outboundPolicy) destination(raw string) (*url.URL, string, string, error) {
	u, host, port, err := parseDestination(raw)
	if err != nil || !p.hosts[net.JoinHostPort(host, port)] {
		return nil, "", "", errDestination
	}
	return u, host, port, nil
}

// IsGlobalUnicast includes private and several special-use ranges. Also
// exclude non-public reservations and IPv6 transition or translation ranges.
var specialAddresses = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

var publicIPv6 = netip.MustParsePrefix("2000::/3")

func (p outboundPolicy) permits(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !publicIPv6.Contains(ip)) {
		return false
	}
	for _, prefix := range specialAddresses {
		if prefix.Contains(ip) {
			return false
		}
	}
	if len(p.ranges) == 0 {
		return true
	}
	for _, prefix := range p.ranges {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func (p outboundPolicy) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	ips, err := p.lookup(ctx, "ip", host+".")
	if err != nil || len(ips) == 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errDNS
	}
	for _, ip := range ips {
		if !p.permits(ip.Unmap()) {
			return nil, errDestination
		}
	}
	return ips, nil
}

type dialFunc func(context.Context, string, string) (net.Conn, error)

func (p outboundPolicy) transport(dial dialFunc) *http.Transport {
	return &http.Transport{
		DisableKeepAlives:      true,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  8 * time.Second,
		MaxResponseHeaderBytes: 32 << 10,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			host = strings.ToLower(host)
			if err != nil || !p.hosts[net.JoinHostPort(host, port)] {
				return nil, errDestination
			}
			// The HTTP transport may detach the request deadline before dialing.
			ctx, cancelDial := context.WithTimeout(ctx, sendTimeout)
			defer cancelDial()
			ips, err := p.resolve(ctx, host)
			if err != nil {
				return nil, err
			}
			for index, ip := range ips {
				// Give the remaining addresses a share of the call deadline if one route is down.
				dialCtx := ctx
				cancel := func() {}
				if deadline, ok := ctx.Deadline(); ok && index+1 < len(ips) {
					dialCtx, cancel = context.WithTimeout(ctx, time.Until(deadline)/time.Duration(len(ips)-index))
				}
				conn, dialErr := dial(dialCtx, network, net.JoinHostPort(ip.Unmap().String(), port))
				cancel()
				if dialErr == nil {
					return conn, nil
				}
				err = dialErr
			}
			return nil, err
		},
	}
}

const minimumKeyBytes = 32
const maximumKeyBytes = 4096

// openRef 只開啟維運端放在機密目錄內、符合大小限制的一般檔案。
func (p outboundPolicy) openRef(ref string, minimum, maximum int64) (*os.Root, string, error) {
	match := keyReference.FindStringSubmatch(ref)
	if p.keyDir == "" || match == nil {
		return nil, "", errReference
	}
	root, err := os.OpenRoot(p.keyDir)
	if err != nil {
		return nil, "", err
	}
	info, err := root.Stat(match[1])
	if err != nil || !info.Mode().IsRegular() || info.Size() < minimum || info.Size() > maximum {
		_ = root.Close()
		return nil, "", errReference
	}
	return root, match[1], nil
}

func (p outboundPolicy) keyConfigured(ref string) bool {
	root, _, err := p.openRef(ref, minimumKeyBytes, maximumKeyBytes)
	if err != nil {
		return false
	}
	_ = root.Close()
	return true
}

func (p outboundPolicy) readRef(ref string, minimum, maximum int64) ([]byte, error) {
	root, name, err := p.openRef(ref, minimum, maximum)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	value, err := io.ReadAll(io.LimitReader(file, maximum+1))
	if err != nil || int64(len(value)) < minimum || int64(len(value)) > maximum {
		return nil, errReference
	}
	return value, nil
}

func (p outboundPolicy) signingKey(ref string) ([]byte, error) {
	return p.readRef(ref, minimumKeyBytes, maximumKeyBytes)
}

// webhookURL 讀取聊天網址參照。回傳值是機密，不得進入回應或日誌。
func (p outboundPolicy) webhookURL(ref string) (string, error) {
	value, err := p.readRef(ref, 1, maximumKeyBytes)
	return strings.TrimSpace(string(value)), err
}

type outcome struct {
	httpStatus *int
	code       string
	retry      bool
}

func newRequest(ctx context.Context, job deliveryJob, address string, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Husky-Event-Id", job.eventID)
	req.Header.Set("X-Husky-Delivery-Id", job.id)
	return req, nil
}

func signedRequest(ctx context.Context, job deliveryJob, key []byte, now time.Time) (*http.Request, error) {
	req, err := newRequest(ctx, job, job.url, job.payload)
	if err != nil {
		return nil, err
	}
	timestamp := strconv.FormatInt(now.Unix(), 10)
	mac := hmac.New(sha256.New, key)
	_, _ = fmt.Fprint(mac, timestamp, ".")
	_, _ = mac.Write(job.payload)
	req.Header.Set("X-Husky-Timestamp", timestamp)
	req.Header.Set("X-Husky-Signature", "v1="+hex.EncodeToString(mac.Sum(nil)))
	return req, nil
}

func send(ctx context.Context, p outboundPolicy, transport http.RoundTripper, job deliveryJob) outcome {
	address := job.url
	chat := job.format == formatSlack || job.format == formatTeams
	if chat {
		var err error
		if address, err = p.webhookURL(job.urlRef); err != nil {
			return outcome{code: "url_ref_unavailable", retry: true}
		}
	}
	if _, _, _, err := p.destination(address); err != nil {
		return outcome{code: "destination_rejected"}
	}
	call, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	var req *http.Request
	var err error
	if chat {
		var body []byte
		if body, err = chatMessage(job.format, job.boardName, job.payload); err != nil {
			return outcome{code: "invalid_payload"}
		}
		req, err = newRequest(call, job, address, body)
	} else {
		key, keyErr := p.signingKey(job.keyRef)
		if keyErr != nil {
			return outcome{code: "signing_key_unavailable", retry: true}
		}
		req, err = signedRequest(call, job, key, time.Now())
	}
	if err != nil {
		return outcome{code: "destination_rejected"}
	}
	// RoundTrip sends exactly one request, with TLS hostname verification and no redirect following.
	resp, err := transport.RoundTrip(req)
	if err != nil {
		var certError *tls.CertificateVerificationError
		var netError net.Error
		switch {
		case errors.Is(err, errDestination):
			return outcome{code: "destination_rejected"}
		case errors.Is(err, errDNS):
			return outcome{code: "dns_error", retry: true}
		case errors.As(err, &certError):
			return outcome{code: "tls_verification_failed"}
		case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netError) && netError.Timeout():
			return outcome{code: "timeout", retry: true}
		default:
			return outcome{code: "network_error", retry: true}
		}
	}
	_ = resp.Body.Close()
	status := resp.StatusCode
	switch {
	case status >= 200 && status <= 299:
		return outcome{httpStatus: &status}
	case status >= 300 && status <= 399:
		return outcome{httpStatus: &status, code: "redirect_rejected"}
	case status >= 100 && status <= 599:
		return outcome{httpStatus: &status, code: "http_status", retry: status == 408 || status == 429 || status >= 500}
	default:
		return outcome{code: "invalid_response"}
	}
}
