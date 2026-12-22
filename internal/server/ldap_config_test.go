package server

import (
	"crypto/tls"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLDAPConfiguration(t *testing.T) {
	base := LDAPConfig{PublicBaseURL: "https://husky.example", URL: "ldaps://DIRECTORY.example", BaseDN: "dc=example", SessionTTL: time.Hour, RequiredGroupDN: `cn=ops\,team,dc=example,cn=staff,dc=example`}
	for key, change := range map[string]func(*LDAPConfig){
		"PUBLIC_BASE_URL":         func(c *LDAPConfig) { c.PublicBaseURL = "http://husky.example" },
		"SESSION_TTL":             func(c *LDAPConfig) { c.SessionTTL = time.Hour + time.Second },
		"LDAP_STARTTLS":           func(c *LDAPConfig) { c.URL = "ldap://directory.example" },
		"LDAP_REQUIRED_GROUP_DN":  func(c *LDAPConfig) { c.RequiredGroupDN = "" },
		"LDAP_USER_FILTER":        func(c *LDAPConfig) { c.UserFilter = "(uid=*)" },
		"LDAP_GROUP_FILTER":       func(c *LDAPConfig) { c.GroupBaseDN = "dc=example" },
		"LDAP_BIND_PASSWORD_FILE": func(c *LDAPConfig) { c.BindDN = "cn=reader,dc=example" },
		"LDAP_BASE_DN":            func(c *LDAPConfig) { c.BaseDN = "" },
		"LDAP_CA_FILE":            func(c *LDAPConfig) { c.CAFile = "missing.pem" },
	} {
		t.Run(key, func(t *testing.T) {
			c := base
			change(&c)
			if _, err := NewLDAPClient(c); err == nil || !strings.Contains(err.Error(), "HUSKY_"+key) {
				t.Fatalf("unexpected validation result %v", err)
			}
		})
	}
	client, err := NewLDAPClient(base)
	if err != nil {
		t.Fatal(err)
	}
	if client.config.Issuer != "ldaps://directory.example:636/dc=example" || client.tls.MinVersion != tls.VersionTLS12 || client.tls.InsecureSkipVerify {
		t.Fatal("invalid defaults")
	}
	if !client.matches("CN=Staff,DC=example") || !client.matches(`cn=ops\,team,dc=example`) || client.matches("cn=staff,dc=other") {
		t.Fatal("group DN mismatch")
	}
	base.RequiredGroupDN = ""
	base.AllowAnyUser = true
	if _, err := NewLDAPClient(base); err != nil {
		t.Fatal(err)
	}
	if got := directoryFilter("(uid=%s)", "*)(uid=*))(|(uid=*"); got != `(uid=\2a\29\28uid=\2a\29\29\28|\28uid=\2a)` {
		t.Fatal(got)
	}
}

func TestLoginIPWindow(t *testing.T) {
	var limit loginLimiter
	now := time.Now()
	for i := range 30 {
		if !limit.allow(fmt.Sprintf("192.0.2.1:%d", i), fmt.Sprint(i), now) {
			t.Fatal("premature IP limit")
		}
	}
	if limit.allow("192.0.2.1:50", "new", now) || !limit.allow("192.0.2.2:50", "new", now) || !limit.allow("192.0.2.1:50", "new", now.Add(time.Minute)) {
		t.Fatal("IP rate limit or expiration failed")
	}
}

func TestLDAPConstruction(t *testing.T) {
	dir := t.TempDir()
	write := func(name, value string) string {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	ca := write("ca", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})))
	base := LDAPConfig{PublicBaseURL: "https://app.example", URL: "ldap://HOST.example", StartTLS: true, BaseDN: "dc=test", AllowAnyUser: true, SessionTTL: time.Microsecond, BindDN: "cn=test", BindPasswordFile: write("bind", dir+"\r\n"), CAFile: ca}
	client, err := NewLDAPClient(base)
	if err != nil {
		t.Fatal(err)
	}
	if client.config.Issuer != "ldap://host.example:389/dc=test" || client.addr != "host.example:389" || client.tls.ServerName != "host.example" || client.config.Timeout != 10*time.Second || client.password != dir || client.tls.RootCAs == nil {
		t.Fatal("unexpected StartTLS defaults or file handling")
	}
	base.URL = "ldap://[::1]:01389"
	base.Issuer = "custom"
	if c, err := NewLDAPClient(base); err != nil || c.addr != "[::1]:1389" || c.config.Issuer != "custom" {
		t.Fatalf("explicit issuer or port: %v", err)
	}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	base.URL = "ldap://" + listener.Addr().String()
	base.CAFile = filepath.Join(dir, "missing")
	for _, tc := range []struct {
		change func(*LDAPConfig)
		msg    string
	}{
		{func(c *LDAPConfig) { c.Timeout = -1; c.URL = "" }, "HUSKY_LDAP_TIMEOUT must be positive"},
		{func(c *LDAPConfig) { c.URL = "ldap://host/path" }, "invalid HUSKY_LDAP_URL"},
		{func(c *LDAPConfig) { c.URL = "ldaps://host:0" }, "HUSKY_LDAP_STARTTLS must be true for ldap:// and false for ldaps://"},
		{func(c *LDAPConfig) { c.URL = "ldap://host:65536" }, "invalid HUSKY_LDAP_URL port"},
		{func(c *LDAPConfig) { c.BaseDN = "bad"; c.GroupFilter = "bad" }, "invalid HUSKY_LDAP_BASE_DN"},
		{func(c *LDAPConfig) { c.GroupBaseDN = "bad"; c.GroupFilter = "bad" }, "invalid HUSKY_LDAP_GROUP_BASE_DN"},
		{func(c *LDAPConfig) { c.GroupBaseDN = "dc=test"; c.GroupFilter = "(cn=%s%s)" }, "invalid HUSKY_LDAP_GROUP_FILTER: expected one %s"},
		{func(c *LDAPConfig) { c.RequiredGroupDN = "bad" }, "invalid HUSKY_LDAP_REQUIRED_GROUP_DN"},
		{func(c *LDAPConfig) { c.BindPasswordFile = c.CAFile }, "cannot read HUSKY_LDAP_BIND_PASSWORD_FILE"},
		{func(c *LDAPConfig) { c.BindPasswordFile = write("empty", "\n") }, "empty HUSKY_LDAP_BIND_PASSWORD_FILE"},
		{func(c *LDAPConfig) { c.CAFile = c.BindPasswordFile }, "cannot load HUSKY_LDAP_CA_FILE"},
	} {
		c := base
		tc.change(&c)
		if got, err := NewLDAPClient(c); got != nil || err == nil || err.Error() != tc.msg {
			t.Errorf("got %v, want %s", err, tc.msg)
		}
	}
	if err := listener.SetDeadline(time.Now().Add(20 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if conn != nil {
		conn.Close()
		t.Fatal("unexpected directory connection")
	}
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestReadLDAPConfig(t *testing.T) {
	env := map[string]string{}
	read := func() (*LDAPConfig, error) { return ReadLDAPConfig(func(key string) string { return env[key] }) }
	defaults, err := read()
	if err != nil || defaults.Timeout != 10*time.Second || defaults.SessionTTL != time.Hour || defaults.AllowAnyUser || defaults.StartTLS || defaults.UserIDAttr != "entryUUID" {
		t.Fatalf("defaults %+v %v", defaults, err)
	}
	for _, tc := range []struct{ key, value, reason string }{
		{"HUSKY_LDAP_STARTTLS", "yes", "must be true or false"},
		{"HUSKY_LDAP_ALLOW_ANY_USER", "1", "must be true or false"},
		{"HUSKY_LDAP_TIMEOUT", "-1s", "must be a positive duration"},
		{"HUSKY_SESSION_TTL", "0", "must be a positive duration"},
		{"HUSKY_SESSION_TTL", "soon", "must be a positive duration"},
	} {
		env[tc.key] = tc.value
		if c, err := read(); c != nil || err == nil || err.Error() != tc.key+" "+tc.reason {
			t.Errorf("%s: %v", tc.key, err)
		}
		delete(env, tc.key)
	}
	env = map[string]string{
		"HUSKY_PUBLIC_BASE_URL": "https://app.example/husky/",
		"HUSKY_LDAP_URL":        " ldap://dir.example ", "HUSKY_LDAP_STARTTLS": " true ",
		"HUSKY_LDAP_ALLOW_ANY_USER": "true", "HUSKY_LDAP_BASE_DN": "dc=example",
		"HUSKY_LDAP_TIMEOUT": "250ms", "HUSKY_SESSION_TTL": "30m",
	}
	c, err := read()
	if err != nil || c.Timeout != 250*time.Millisecond || c.SessionTTL != 30*time.Minute {
		t.Fatalf("overrides %+v %v", c, err)
	}
	client, err := NewLDAPClient(*c)
	if err != nil || client.config.Issuer != "ldap://dir.example:389/dc=example" {
		t.Fatalf("unexpected client configuration: %v", err)
	}
}
