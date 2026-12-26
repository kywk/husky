package main

import "testing"

func TestEmbeddedWorker(t *testing.T) {
	for _, test := range []struct {
		setting         string
		enabled, failed bool
	}{
		{setting: ""},
		{setting: "false"},
		{setting: "true", enabled: true},
		{setting: "maybe", failed: true},
	} {
		t.Run(test.setting, func(t *testing.T) {
			enabled, err := embeddedWorker(test.setting)
			if enabled != test.enabled || (err != nil) != test.failed {
				t.Fatalf("got enabled=%v err=%v", enabled, err)
			}
		})
	}
}
