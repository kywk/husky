package server

import (
	"strings"
	"testing"
	"time"
)

func TestLoginAttemptSealing(t *testing.T) {
	sealer, err := newAttemptSealer("fixture-client-secret")
	if err != nil {
		t.Fatal(err)
	}
	other, err := newAttemptSealer("rotated-client-secret")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	want := loginAttempt{
		state: strings.Repeat("s", 43), nonce: strings.Repeat("n", 43), verifier: strings.Repeat("v", 43),
		returnTo: "/" + strings.Repeat("a", maxReturnPath-1), expiresAt: now.Add(attemptTTL),
	}
	value := sealer.seal(want)
	if len(attemptCookie)+len(value) > 4000 || strings.Contains(value, want.verifier) {
		t.Fatalf("sealed cookie is too large (%d) or readable", len(value))
	}
	if got, ok := sealer.open(value, now); !ok || got != want {
		t.Fatal("sealed attempt did not round trip")
	}
	if _, ok := sealer.open(value, want.expiresAt); ok {
		t.Fatal("expired attempt was accepted")
	}
	if _, ok := other.open(value, now); ok {
		t.Fatal("attempt sealed with another secret was accepted")
	}
	for _, invalid := range []string{"", "not base64!", value[:len(value)-4]} {
		if _, ok := sealer.open(invalid, now); ok {
			t.Fatal("invalid attempt was accepted")
		}
	}
}
