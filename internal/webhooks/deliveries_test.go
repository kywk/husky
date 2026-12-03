package webhooks

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestWebhookDeliveryCursorRequiresUnchangedScope(t *testing.T) {
	block, err := aes.NewCipher(make([]byte, 32))
	must(t, err)
	codec, err := cipher.NewGCMWithRandomNonce(block)
	must(t, err)
	expected := deliveryCursor{ID: "10000000-0000-4000-8000-000000008001", At: time.Unix(100_000, 0).UTC()}
	binding := []byte(`["webhook-deliveries-v1","subject","workspace","board","dev","endpoint","25"]`)
	body, err := json.Marshal(expected)
	must(t, err)
	raw := codec.Seal(nil, nil, body, binding)
	got, err := parseCursor(codec, base64.RawURLEncoding.EncodeToString(raw), binding)
	must(t, err)
	if got != expected {
		t.Fatalf("cursor changed the sort key: %+v", got)
	}
	other := []byte(`["webhook-deliveries-v1","subject","workspace","board","dev","endpoint","50"]`)
	if _, err := parseCursor(codec, base64.RawURLEncoding.EncodeToString(raw), other); !errors.Is(err, errInvalidCursor) {
		t.Fatalf("cursor accepted with a different page length: %v", err)
	}
	raw[len(raw)-1] ^= 1
	if _, err := parseCursor(codec, base64.RawURLEncoding.EncodeToString(raw), binding); !errors.Is(err, errInvalidCursor) {
		t.Fatalf("modified cursor was accepted: %v", err)
	}
}
