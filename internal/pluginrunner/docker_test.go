package pluginrunner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExecuteCleanup(t *testing.T) {
	for _, tc := range []struct {
		name, execution, reason string
		releases                int
		keep                    bool
	}{
		{"input", "failed", "invalid_input", 0, false},
		{"reserve", "failed", "isolation_unavailable", 0, false},
		{"nil", "failed", "isolation_unavailable", 0, true},
		{"create", "failed", "create_failed", 1, false},
		{"cancel", "canceled", "", 1, false},
		{"timeout", "timed_out", "", 1, false},
		{"oom", "failed", "container_failed", 1, false},
		{"exit", "succeeded", "", 1, false},
		{"release", "succeeded", "", 1, true},
		{"remove", "unknown", "cleanup_unconfirmed", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, bin := t.TempDir(), t.TempDir()
			script := `#!/bin/sh
shift 2
mode=` + tc.name + `
case "$1" in
 image) echo 0 ;;
 create) [ "$mode" != create ] || exit 1 ;;
 wait) if [ "$mode" = cancel ] || [ "$mode" = timeout ]; then
          touch "$HOME/../waiting"
          exec sleep 10
       fi ;;
 inspect) if [ "$mode" = oom ]; then echo exited true 0; else echo exited false 0; fi ;;
 rm) echo rm >> "$HOME/../removed"
     if [ "$mode" != remove ]; then echo "$3"; fi ;;
 start) exit 0 ;;
 *) exit 1 ;;
esac`
			if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			releases := 0
			d := Docker{BaseDir: base, Reserve: func(string, int64) (func() error, error) {
				switch tc.name {
				case "input":
					t.Fatal("reserved before staging")
				case "reserve":
					return nil, invalid
				case "nil":
					return nil, nil
				}
				return func() error {
					releases++
					if tc.name == "release" {
						return invalid
					}
					return nil
				}, nil
			}}
			inputs := map[string][]File{"source": {{Path: "file"}}}
			if tc.name == "input" {
				inputs["source"][0].Path = "../file"
			}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if tc.name == "timeout" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, time.Second)
				defer stop()
			}
			if tc.name == "cancel" {
				go func() {
					for ctx.Err() == nil {
						if _, err := os.Stat(filepath.Join(base, "waiting")); err == nil {
							cancel()
							return
						}
						time.Sleep(time.Millisecond)
					}
				}()
			}
			r := d.execute(ctx, fixture("scan"), inputs)
			dirs, err := filepath.Glob(filepath.Join(base, "husky-*"))
			if err != nil || r.Execution != tc.execution || r.Reason != tc.reason || releases != tc.releases || len(dirs) > 1 || (len(dirs) == 1) != tc.keep {
				t.Fatalf("%+v releases=%d dirs=%v", r, releases, dirs)
			}
			if tc.name == "release" {
				if len(r.Warnings) != 1 || r.Warnings[0] != "cleanup_failed" {
					t.Fatal(r)
				}
			} else if len(r.Warnings) != 0 {
				t.Fatal(r)
			}
			if tc.name == "timeout" || tc.name == "cancel" {
				if _, err := os.Stat(filepath.Join(base, "waiting")); err != nil {
					t.Fatal(err)
				}
			}
			if tc.releases > 0 || tc.name == "remove" {
				if data, err := os.ReadFile(filepath.Join(base, "removed")); err != nil || string(data) != "rm\n" {
					t.Fatal("removal", data, err)
				}
			}
		})
	}
}
