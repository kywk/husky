package server

import (
	"net/http/httptest"
	"testing"
)

func TestClientAddressTrustsOnlyConfiguredProxies(t *testing.T) {
	trusted, err := ParseTrustedProxies("10.0.0.0/8, 192.0.2.10")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ peer, xff, want string }{
		{"203.0.113.7:4000", "198.51.100.1", "203.0.113.7"},                    // untrusted peer: header ignored
		{"10.1.2.3:4000", "198.51.100.1", "198.51.100.1"},                      // trusted proxy
		{"10.1.2.3:4000", "6.6.6.6, 198.51.100.1, 192.0.2.10", "198.51.100.1"}, // forged prefix skipped
		{"10.1.2.3:4000", "not-an-ip", "10.1.2.3"},                             // malformed chain
		{"10.1.2.3:4000", "", "10.1.2.3"},                                      // no header
		{"[::ffff:10.1.2.3]:4000", "198.51.100.9", "198.51.100.9"},             // mapped IPv4 peer
	} {
		r := httptest.NewRequest("POST", "/auth/login", nil)
		r.RemoteAddr = tc.peer
		if tc.xff != "" {
			r.Header.Set("X-Forwarded-For", tc.xff)
		}
		if got := clientAddress(r, trusted); got != tc.want {
			t.Errorf("peer %s xff %q: got %s want %s", tc.peer, tc.xff, got, tc.want)
		}
	}
	for _, bad := range []string{"0.0.0.0/0", "10.0.0.0/33", "proxy.example"} {
		if _, err := ParseTrustedProxies(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
