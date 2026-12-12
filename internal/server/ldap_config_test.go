package server

import (
	"crypto/tls"
	"fmt"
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
