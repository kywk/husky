package main

import "testing"

func TestWorkerRejectsMissingDatabase(t *testing.T) {
	for _, tc := range []struct{ dsn, want string }{{" ", "HUSKY_DATABASE_URL is required"}, {"postgres://%", "invalid HUSKY_DATABASE_URL"}} {
		t.Setenv("HUSKY_DATABASE_URL", tc.dsn)
		if err := run(t.Context()); err == nil || err.Error() != tc.want {
			t.Errorf("got %v want %s", err, tc.want)
		}
	}
}
