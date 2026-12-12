package main

import (
	"strings"
	"testing"
	"time"
)

func TestAPIAuthOptions(t *testing.T) {
	for _, test := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"legacy flag", map[string]string{"HUSKY_DEV_ADMIN_ENABLED": "unparseable"}, "HUSKY_DEV_ADMIN_ENABLED"},
		{"unknown mode", map[string]string{"HUSKY_AUTH_MODE": "unknown"}, "HUSKY_AUTH_MODE"},
		{"legacy enabled with LDAP", map[string]string{"HUSKY_AUTH_MODE": "ldap", "HUSKY_DEV_ADMIN_ENABLED": "true"}, "HUSKY_DEV_ADMIN_ENABLED"},
		{"legacy token with LDAP", map[string]string{"HUSKY_AUTH_MODE": "ldap", "HUSKY_DEV_ADMIN_TOKEN": "dev"}, "HUSKY_DEV_ADMIN_TOKEN"},
		{"invalid open admission", map[string]string{"HUSKY_AUTH_MODE": "ldap", "HUSKY_LDAP_ALLOW_ANY_USER": "yes please"}, "HUSKY_LDAP_ALLOW_ANY_USER"},
		{"invalid duration", map[string]string{"HUSKY_AUTH_MODE": "ldap", "HUSKY_SESSION_TTL": "five hours"}, "HUSKY_SESSION_TTL"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := readAuthOptions(func(key string) string { return test.env[key] })
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want an error identifying %s", err, test.want)
			}
		})
	}

	env := map[string]string{"HUSKY_DEV_ADMIN_ENABLED": "true", "HUSKY_DEV_ADMIN_TOKEN": "dev"}
	options, ldap, err := readAuthOptions(func(key string) string { return env[key] })
	if err != nil || ldap != nil || !options.DevelopmentAdminEnabled || options.DevelopmentAdminToken != "dev" {
		t.Fatal("legacy environment did not retain development administrator mode")
	}
	env = map[string]string{
		"HUSKY_AUTH_MODE": "ldap", "HUSKY_PUBLIC_BASE_URL": "https://husky.example/husky/",
		"HUSKY_LDAP_URL": "ldaps://directory.example", "HUSKY_LDAP_BASE_DN": "dc=example",
		"HUSKY_LDAP_REQUIRED_GROUP_DN": "cn=login,dc=example",
	}
	options, ldap, err = readAuthOptions(func(key string) string { return env[key] })
	if err != nil || ldap == nil || ldap.SessionTTL != time.Hour || ldap.Timeout != 10*time.Second || ldap.UserIDAttr != "entryUUID" || ldap.RequiredGroupDN != "cn=login,dc=example" || options.DevelopmentAdminEnabled {
		t.Fatal("LDAP settings or defaults not loaded")
	}
	if ldap.AllowAnyUser {
		t.Fatal("open admission must be off by default")
	}
	env["HUSKY_LDAP_ALLOW_ANY_USER"] = "true"
	if _, ldap, err = readAuthOptions(func(key string) string { return env[key] }); err != nil || !ldap.AllowAnyUser {
		t.Fatal("open admission was not selected")
	}
}
