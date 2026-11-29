package domain_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"husky/internal/domain"
)

func TestSessionResponseContract(t *testing.T) {
	session := domain.Session{
		User: domain.NamedUser{
			ID: "201c15a4-e7b8-4040-8e83-de1c31e7ad08", DisplayName: "王小明", Email: "ming@example.com",
		},
		ExpiresAt: time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC),
		CSRFToken: "example-csrf-token",
	}
	data, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	wantJSON := `{
		"user": {"id": "201c15a4-e7b8-4040-8e83-de1c31e7ad08", "displayName": "王小明", "email": "ming@example.com"},
		"expiresAt": "2026-11-29T08:00:00Z",
		"csrfToken": "example-csrf-token"
	}`
	var got, want map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(wantJSON), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("session response = %s", data)
	}
}
