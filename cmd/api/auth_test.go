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
		{"legacy enabled with OIDC", map[string]string{"HUSKY_AUTH_MODE": "oidc", "HUSKY_DEV_ADMIN_ENABLED": "true"}, "HUSKY_DEV_ADMIN_ENABLED"},
		{"legacy token with OIDC", map[string]string{"HUSKY_AUTH_MODE": "oidc", "HUSKY_DEV_ADMIN_TOKEN": "dev"}, "HUSKY_DEV_ADMIN_TOKEN"},
		{"invalid open admission", map[string]string{"HUSKY_AUTH_MODE": "oidc", "HUSKY_OIDC_ALLOW_ANY_USER": "yes please"}, "HUSKY_OIDC_ALLOW_ANY_USER"},
		{"invalid duration", map[string]string{"HUSKY_AUTH_MODE": "oidc", "HUSKY_SESSION_TTL": "five hours"}, "HUSKY_SESSION_TTL"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := readAuthOptions(func(key string) string { return test.env[key] })
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want an error identifying %s", err, test.want)
			}
		})
	}

	env := map[string]string{"HUSKY_DEV_ADMIN_ENABLED": "true", "HUSKY_DEV_ADMIN_TOKEN": "dev"}
	options, oidc, err := readAuthOptions(func(key string) string { return env[key] })
	if err != nil || oidc != nil || !options.DevelopmentAdminEnabled || options.DevelopmentAdminToken != "dev" {
		t.Fatal("legacy environment did not retain development administrator mode")
	}
	env = map[string]string{
		"HUSKY_AUTH_MODE": "oidc", "HUSKY_PUBLIC_BASE_URL": "https://husky.example/husky/",
		"HUSKY_OIDC_ISSUER": "https://issuer.example/realm", "HUSKY_OIDC_CLIENT_ID": "husky",
		"HUSKY_OIDC_CLIENT_SECRET_FILE": "/secrets/husky", "HUSKY_OIDC_CA_FILE": "/secrets/ca",
		"HUSKY_OIDC_REQUIRED_ROLE": "login",
	}
	options, oidc, err = readAuthOptions(func(key string) string { return env[key] })
	if err != nil || oidc == nil || options.DevelopmentAdminEnabled || options.DevelopmentAdminToken != "" ||
		oidc.SessionTTL != time.Hour || oidc.RequiredRole != "login" || oidc.ClientSecretFile != "/secrets/husky" ||
		oidc.CAFile != "/secrets/ca" || oidc.ClientID != "husky" || oidc.Issuer != "https://issuer.example/realm" ||
		oidc.PublicBaseURL != "https://husky.example/husky/" {
		t.Fatal("OIDC environment did not select the expected provider settings")
	}
	if oidc.AllowAnyUser {
		t.Fatal("open admission must be off by default")
	}
	env["HUSKY_OIDC_ALLOW_ANY_USER"] = "true"
	if _, oidc, err = readAuthOptions(func(key string) string { return env[key] }); err != nil || !oidc.AllowAnyUser {
		t.Fatal("open admission was not selected")
	}
}
