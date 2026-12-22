package pluginrunner

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

func (p *Proxy) ready() bool {
	return p != nil && (p.Forward != nil || p.Authorize != nil && p.Claim != nil && p.Finish != nil)
}

// Send performs one controlled action, or delegates it entirely to the worker.
func (p *Proxy) Send(ctx context.Context, d Delivery) Receipt {
	if !p.ready() {
		return Receipt{Status: "failed"}
	}
	if p.Forward != nil {
		r, err := p.Forward(ctx, d)
		if err != nil || r.Key != deliveryKey(d) || (r.Status != "succeeded" && r.Status != "failed" && r.Status != "unknown") {
			return Receipt{Key: deliveryKey(d), Status: "unknown"}
		}
		return r
	}
	return p.deliver(ctx, d, post)
}

func (p *Proxy) deliver(ctx context.Context, d Delivery, dispatch func(context.Context, Endpoint, string, Delivery) string) Receipt {
	receipt := Receipt{Key: deliveryKey(d), Status: "unknown"}
	prior, err := p.Claim(ctx, receipt.Key, d)
	if err != nil {
		return receipt
	}
	if prior != "" {
		if prior == "succeeded" || prior == "failed" {
			receipt.Status = prior
		}
		return receipt
	}
	receipt.Status = "failed"
	if ep, err := p.Authorize(ctx, d); err == nil && ctx.Err() == nil {
		receipt.Status = dispatch(ctx, ep, receipt.Key, d)
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if p.Finish(finish, receipt) != nil {
		receipt.Status = "unknown"
	}
	return receipt
}

// Only explicitly approved public IPv4 destinations. No fallback to system
// proxies, private networks, unapproved DNS answers or redirects.
func approved(ips []netip.Addr, allow []string) bool {
	if len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() || !slices.Contains(allow, ip.String()) {
			return false
		}
		for _, cidr := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3", "168.63.129.16/32"} {
			if netip.MustParsePrefix(cidr).Contains(ip) {
				return false
			}
		}
	}
	return true
}

func post(ctx context.Context, ep Endpoint, key string, d Delivery) string {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	u, err := url.Parse(ep.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" && u.Port() != "443" || u.Fragment != "" || ep.Bearer == "" || strings.ContainsAny(ep.Bearer, "\r\n") {
		return "failed"
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", u.Hostname())
	if err != nil || !approved(ips, ep.AllowedIPs) {
		return "failed"
	}
	target := net.JoinHostPort(ips[0].String(), "443")
	transport := &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 16384, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp4", target)
	}}
	body, _ := json.Marshal(d)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.URL, bytes.NewReader(body))
	if err != nil {
		return "failed"
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+ep.Bearer)
	req.Header.Set("Idempotency-Key", key)
	res, err := transport.RoundTrip(req)
	if err != nil {
		return "unknown"
	}
	res.Body.Close()
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return "succeeded"
	}
	return "unknown"
}

func deliveryKey(d Delivery) string {
	key, _ := json.Marshal([]string{d.WorkspaceID, d.FamilyID, d.StepID, d.Action, d.Alias})
	return digest(key)
}
