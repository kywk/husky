package main

import "testing"

func TestEmbeddedWorker(t *testing.T) {
	for _, test := range []struct {
		name, setting, webDir       string
		enabled, deprecated, failed bool
	}{
		{name: "default API only"},
		{name: "legacy bundled web", webDir: "web", enabled: true, deprecated: true},
		{name: "bundled web with separate worker", setting: "false", webDir: "web"},
		{name: "embedded without bundled web", setting: "true", enabled: true},
		{name: "invalid", setting: "maybe", failed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := map[string]string{"HUSKY_EMBEDDED_WORKER": test.setting, "HUSKY_BUNDLED_WEB_DIR": test.webDir}
			enabled, deprecated, err := embeddedWorker(func(key string) string { return env[key] })
			if enabled != test.enabled || deprecated != test.deprecated || (err != nil) != test.failed {
				t.Fatalf("got enabled=%v deprecated=%v err=%v", enabled, deprecated, err)
			}
		})
	}
}
