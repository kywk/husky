package contractsample

import (
	"encoding/json"
	"testing"
	"time"

	"husky/internal/domain"
)

func TestSampleOverridesAndRecursion(t *testing.T) {
	type node struct {
		Name     string
		Hidden   string `json:"-"`
		Next     *node
		Children []node
		Status   domain.RunStatus
		At       time.Time
		Raw      json.RawMessage
		Flags    map[string][2]bool
	}
	got := Of[node](Values{"node.Name": "first"}, Values{"node.Name": "last"})
	if got.Name != "last" || got.Hidden != "" || got.Status != domain.RunQueued || got.At.Format(time.RFC3339) != "2026-01-02T03:04:05Z" || string(got.Raw) != "{}" || got.Flags["sample"] != [2]bool{true, true} {
		t.Fatalf("sample %+v", got)
	}
	if got.Next == nil || got.Next.Name != "last" || got.Next.Next != nil || len(got.Children) != 1 || got.Children[0].Children != nil {
		t.Fatal("unexpected recursion depth")
	}
}
