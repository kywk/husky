package artifacts

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"husky/internal/hatest"
)

// HA-AC08: replica A writes to the shared root; replica B is started against
// an empty directory (unmounted share). B must refuse to start, and cleanup
// must never treat a file it cannot see as already deleted.
func TestHAArtifactRootMismatch(t *testing.T) {
	a, shared := newTestDirectory(t)
	if err := a.Put(t.Context(), "object", strings.NewReader("payload")); err != nil {
		t.Fatal(err)
	}
	// Same mount on another node: readable with an identical digest.
	b, err := openDirectory(shared)
	if err != nil {
		t.Fatal(err)
	}
	f, _, err := b.Open(t.Context(), "object")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(f)
	f.Close()
	if string(data) != "payload" {
		t.Fatal("shared read differs")
	}

	empty := filepath.Join(t.TempDir(), "unmounted")
	t.Setenv("HUSKY_ARTIFACT_DIRECTORY", empty)
	t.Setenv("HUSKY_ARTIFACT_ROOT_ID", "ha-shared-root")
	if _, err := FromEnvironment(nil, nil); err == nil {
		_, statErr := os.Stat(empty)
		hatest.Gap(t, "HA05", "HA-AC08", "service started on an unmarked empty directory (created=%v)", statErr == nil)
	}
	wrong, err := openDirectory(empty)
	if err != nil {
		t.Fatal(err)
	}
	if err := wrong.Remove(t.Context(), "object"); err == nil || errors.Is(err, fs.ErrNotExist) {
		hatest.Gap(t, "HA05", "HA-AC08", "cleanup on a wrong mount reports a missing object as removed")
	}
}
