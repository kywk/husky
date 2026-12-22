package contractsample

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func TestCheckStableContract(t *testing.T) {
	root := t.TempDir()
	pkg := filepath.Join(root, "internal", "fixture")
	out := filepath.Join(root, "web", "tests", "contracts")
	for _, dir := range []string{pkg, out} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(pkg)
	imports := map[string][]string{"z": {"Last"}, "a": {"First"}}
	samples := []Sample{{Name: "sample", TSType: "First", Value: map[string]any{"enabled": false}}}
	t.Setenv(updateEnv, "1")
	Check(t, "fixture", imports, samples)
	data, err := os.ReadFile(filepath.Join(out, "fixture.gen.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), `import type { First } from '../../src/a'
import type { Last } from '../../src/z'

export const sample = {
  "enabled": false
} satisfies First
`) {
		t.Fatalf("unexpected contract: %s", data)
	}
	t.Setenv(updateEnv, "")
	Check(t, "fixture", imports, samples)
}
