package artifacts

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func markedRoot(t *testing.T, id string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "shared")
	must(t, os.Mkdir(dir, 0700))
	must(t, os.WriteFile(filepath.Join(dir, rootMarker), []byte(id+"\n"), 0600))
	return dir
}

// HA-AC08: with HUSKY_ARTIFACT_ROOT_ID a replica refuses an unmarked or empty
// mount, never creates the root, and cannot remove through a wrong mount.
func TestHAArtifactRootMismatch(t *testing.T) {
	shared := markedRoot(t, "ha-shared-root")
	a, err := openRoot(shared, "ha-shared-root")
	must(t, err)
	must(t, a.Put(t.Context(), "object", strings.NewReader("payload")))
	b, err := openRoot(shared, "ha-shared-root")
	must(t, err)
	f, _, err := b.Open(t.Context(), "object")
	must(t, err)
	data, _ := io.ReadAll(f)
	f.Close()
	if string(data) != "payload" {
		t.Fatal("shared read differs")
	}
	if entries, _ := os.ReadDir(shared); len(entries) != 2 {
		t.Fatalf("partial file left behind: %v", entries)
	}

	empty := filepath.Join(t.TempDir(), "unmounted")
	t.Setenv("HUSKY_ARTIFACT_DIRECTORY", empty)
	t.Setenv("HUSKY_ARTIFACT_ROOT_ID", "ha-shared-root")
	if _, err := FromEnvironment(nil, nil); err == nil {
		t.Fatal("started on a missing root")
	}
	if _, err := os.Stat(empty); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("root directory was created")
	}
	t.Setenv("HUSKY_ARTIFACT_ROOT_ID", "")
	t.Setenv("HUSKY_HA_ENABLED", "true")
	if _, err := FromEnvironment(nil, nil); err == nil {
		t.Fatal("HA without a root ID accepted")
	}

	// The share disappears under a running replica: the marker no longer
	// verifies, so remove and open fail closed instead of reporting absence.
	must(t, os.Rename(filepath.Join(shared, rootMarker), filepath.Join(shared, "moved")))
	if err := b.Remove(t.Context(), "object"); !errors.Is(err, errRootMismatch) {
		t.Fatalf("remove on wrong mount: %v", err)
	}
	if _, _, err := b.Open(t.Context(), "missing"); !errors.Is(err, errRootMismatch) {
		t.Fatalf("open on wrong mount: %v", err)
	}
	if _, err := os.Stat(filepath.Join(shared, "object")); err != nil {
		t.Fatal("object removed through an unverified root")
	}
}

// HA-AC08: each replica's probe must be visible to the others; a node that
// mounted a different directory with a copied marker is not ready.
func TestHAArtifactProbeAcrossReplicas(t *testing.T) {
	db := postgresLedger(t)
	ctx := context.Background()
	shared := markedRoot(t, "root-1")
	other := markedRoot(t, "root-1") // same marker, different storage
	open := func(dir string) *directory {
		d, err := openRoot(dir, "root-1")
		must(t, err)
		return d
	}
	sa := &Service{pool: db.Pool(), replica: "api-a"}
	sb := &Service{pool: db.Pool(), replica: "api-b"}
	must(t, sa.publishProbe(ctx, open(shared)))
	must(t, sb.publishProbe(ctx, open(shared)))
	must(t, checkProbes(ctx, db.Pool(), open(shared), "api-a"))
	must(t, checkProbes(ctx, db.Pool(), open(shared), "api-b"))
	if err := checkProbes(ctx, db.Pool(), open(other), "api-c"); !errors.Is(err, ErrRootDivergent) {
		t.Fatalf("divergent mount reported %v", err)
	}
}
