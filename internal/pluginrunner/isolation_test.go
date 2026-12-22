//go:build runnerintegration

package pluginrunner

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Run only on a dedicated Docker host with a trusted Alpine image, cgroup v2
// and a private TMPDIR visible to the daemon. Non-Linux checks omit output quota.
func TestRunnerIsolation(t *testing.T) {
	if !filepath.IsAbs(os.Getenv("TMPDIR")) {
		t.Fatal("set TMPDIR to a private absolute path on the Docker host")
	}
	base, err := os.MkdirTemp("", "runner-isolation-")
	if err != nil {
		t.Fatal(err)
	}
	// Never recurse into a directory whose unmount or container removal failed.
	t.Cleanup(func() {
		if err := os.Remove(base); err != nil {
			t.Errorf("retained runner directory: %v", err)
		}
	})
	s := fixture("isolation")
	s.Image = os.Getenv("HUSKY_TEST_RUNNER_IMAGE")
	if !strings.HasPrefix(s.Image, "sha256:") || !imageRE.MatchString(s.Image) {
		t.Fatal("set HUSKY_TEST_RUNNER_IMAGE to a local Alpine image ID")
	}
	s.Command = []string{"/bin/sh", "-ec"}
	checks := `
test "$(id -u)" = 65534 || exit 11
test "$(cat /husky/source/sample)" = input || exit 12
test "$(cat /husky/artifacts/sample)" = artifact || exit 13
for path in /husky/source /husky/artifacts /; do
 awk -v p="$path" '$5 == p && $6 ~ /^ro(,|$)/ {found=1} END {exit !found}' /proc/self/mountinfo || exit 14
done
test "$(ls /sys/class/net)" = lo || exit 15
test "$(cat /sys/fs/cgroup/memory.max)" = 134217728 || exit 16
test "$(cat /sys/fs/cgroup/pids.max)" = 128 || exit 17
awk '$1 * 2 != $2 {exit 1}' /sys/fs/cgroup/cpu.max || exit 18
test "$(df -k /husky/tmp | awk 'END {print $2}')" = 8192 || exit 19
`
	reserve := ReserveTmpfs
	if runtime.GOOS == "linux" {
		checks += `test "$(df -k /husky/output | awk 'END {print $2}')" = 8192 || exit 20
`
	} else {
		t.Log("output tmpfs reservation NOT_RUN on non-Linux host")
		reserve = func(dir string, _ int64) (func() error, error) {
			return func() error { return nil }, os.Chmod(dir, 0777)
		}
	}
	s.Args = []string{checks + "printf ok > /husky/output/result"}
	s.Outputs = []Output{{Name: "proof", Path: "result", Required: true}}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	d := Docker{BaseDir: base, Reserve: reserve}
	r := d.execute(ctx, s, map[string][]File{
		"source":    {{Path: "sample", Data: []byte("input")}},
		"artifacts": {{Path: "sample", Data: []byte("artifact")}},
	})
	if r.ExitCode != nil {
		t.Logf("probe exit %d", *r.ExitCode)
	}
	if r.Execution != "succeeded" || len(r.Warnings) != 0 || string(r.Outputs["proof"].Data) != "ok" {
		t.Fatalf("probe: %+v", r)
	}
	if dirs, err := filepath.Glob(filepath.Join(base, "husky-*")); err != nil || len(dirs) != 0 {
		t.Fatalf("residue %v %v", dirs, err)
	}
}
