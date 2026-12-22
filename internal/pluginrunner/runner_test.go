package pluginrunner

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func fixture(id string) Step {
	return Step{ID: id, VersionID: "v1", Enabled: true, Image: "sha256:" + strings.Repeat("a", 64), Command: []string{"/app/run"}, TimeoutSeconds: 2, MemoryMiB: 128, CPUMillis: 500, ScratchMiB: 16}
}

func TestBarrier(t *testing.T) {
	a, b, c := fixture("scan"), fixture("docs"), fixture("mail")
	a.OnError = "stop"
	a.Outputs = []Output{{"report", "scan.json", "application/json", true}}
	c.Bindings = []Binding{{"attachment", "scan", "report", "application/json", true}}
	p := Plan{Groups: [][]Step{{a, b}, {c}}}
	var gate sync.WaitGroup
	gate.Add(2)
	finished := make(chan bool, 2)
	exec := func(ctx context.Context, s Step, m map[string][]File) StepResult {
		r := StepResult{Execution: "succeeded"}
		if s.ID == "mail" {
			files := m["upstream"]
			if len(finished) != 2 || len(files) != 1 || files[0].Path != "attachment" || string(files[0].Data) != "report" {
				t.Error("incorrect barrier or input")
			}
			return r
		}
		gate.Done()
		done := make(chan struct{})
		go func() { gate.Wait(); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
			t.Error("did not overlap")
		}
		if s.ID == "scan" {
			r.Check = "advisory"
			r.Outputs = map[string]File{"report": {Data: []byte("report")}, "extra": {}}
		}
		finished <- true
		return r
	}
	r, err := (Docker{}).run(t.Context(), p, exec)
	if err != nil || r.Execution != "succeeded" || r.Check != "advisory" || r.Steps[2].Execution != "succeeded" {
		t.Fatal(r, err)
	}
	p.Groups = [][]Step{{a, c}}
	if _, err := (Docker{}).run(t.Context(), p, nil); err == nil {
		t.Fatal("same group")
	}
}

func TestStopAndTimeout(t *testing.T) {
	a, b, c := fixture("a"), fixture("b"), fixture("c")
	a.Source = "required"
	a.OnError = "stop"
	b.Artifacts = "optional"
	p := Plan{Groups: [][]Step{{a, b}, {c}}}
	r, e := (Docker{}).run(t.Context(), p, func(context.Context, Step, map[string][]File) StepResult { return StepResult{Execution: "succeeded"} })
	if e != nil || r.Steps[0].Reason != "missing_input" || len(r.Steps[1].Warnings) != 1 || r.Steps[2].Execution != "skipped" {
		t.Fatal(r, e)
	}
	b.TimeoutSeconds = 1
	p.Groups = [][]Step{{b}, {c}}
	r, e = (Docker{}).run(t.Context(), p, func(ctx context.Context, s Step, _ map[string][]File) StepResult {
		if s.ID == "b" {
			<-ctx.Done()
		}
		return StepResult{Execution: "succeeded"}
	})
	if e != nil || r.Steps[0].Execution != "timed_out" || r.Steps[1].Execution != "succeeded" {
		t.Fatal(r, e)
	}
}

func TestIsolation(t *testing.T) {
	s := fixture("a")
	s.Parameters = map[string]any{"msg": "x ; echo secret", "n": 0, "flag": false}
	s.Args = []string{"${parameters.msg}", "${parameters.n}", "${parameters.flag}"}
	args := createArgs(s, "test", "/out", map[string]string{"source": "/src"})
	for _, flag := range []string{"--network=none", "--pull=never", "--read-only", "--user=65534:65534", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--mount=type=bind,src=/src,dst=/husky/source,readonly,bind-recursive=disabled"} {
		if !slices.Contains(args, flag) {
			t.Error(flag)
		}
	}
	if !slices.Equal(args[len(args)-3:], []string{"x ; echo secret", "0", "false"}) {
		t.Fatal(args)
	}
	r, e := (Docker{BaseDir: t.TempDir()}).Run(t.Context(), Plan{Groups: [][]Step{{s}}})
	if e != nil || r.Steps[0].Reason != "isolation_unavailable" {
		t.Fatal(r, e)
	}
	for _, arg := range []string{"--x=${parameters.msg}", "${parameters.missing}"} {
		s.Args = []string{arg}
		if _, err := argv(s); err == nil {
			t.Error(arg)
		}
	}
}

func TestCollection(t *testing.T) {
	dir := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("report", "data")
	write("private", "hidden")
	s := fixture("scan")
	s.Outputs = []Output{{"report", "report", "text/plain", true}}
	s.ResultFile = "result.json"
	s.Check = &Check{"score", "gte", "threshold"}
	s.Parameters = map[string]any{"threshold": 85}
	for body, want := range map[string]string{`{"score":72,"reports":["report"]}`: "advisory", `{"score":85}`: "passed", `{"score":85,"reports":["private"]}`: "", `{"score":null}`: "", `{"score":1,"score":85}`: "", `{"score":"85"}`: "", `{}{}`: ""} {
		write("result.json", body)
		r := collect(dir, s, 0)
		if r.Check != want || want == "" && (r.Reason != "invalid_result" || r.Score != nil) || want != "" && (len(r.Outputs) != 1 || r.Outputs["report"].Digest != digest([]byte("data"))) {
			t.Error(body, r)
		}
	}
	if collect(dir, s, 2).Reason != "exit_code" {
		t.Fatal("exit")
	}
	if err := os.Symlink("private", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(dir, "private"), filepath.Join(dir, "hard")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../escape", "link", "hard", "missing"} {
		s.Outputs[0].Path = path
		if collect(dir, s, 0).Reason != "invalid_output" {
			t.Error(path)
		}
	}
	if stage(filepath.Join(dir, "src"), []File{{Path: "ok", Digest: "bad"}}) == nil {
		t.Fatal("digest")
	}
}

func TestProxy(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "169.254.169.254", "10.0.0.1", "::1", "100.64.1.2"} {
		if approved([]netip.Addr{netip.MustParseAddr(addr)}, []string{addr}) {
			t.Error(addr)
		}
	}
	if approved([]netip.Addr{netip.MustParseAddr("1.1.1.1")}, []string{"8.8.8.8"}) {
		t.Fatal("DNS mismatch")
	}
	prior := ""
	calls := 0
	proxy := &Proxy{
		Claim:     func(context.Context, string, Delivery) (string, error) { return prior, nil },
		Finish:    func(_ context.Context, r Receipt) error { prior = r.Status; return nil },
		Authorize: func(context.Context, Delivery) (Endpoint, error) { return Endpoint{}, nil },
	}
	send := func(context.Context, Endpoint, string, Delivery) string { calls++; return "unknown" }
	d := Delivery{WorkspaceID: "w", FamilyID: "f", StepID: "s", Connection: Connection{"mail", "notify"}}
	first := proxy.deliver(t.Context(), d, send)
	d.AttemptID = "retry"
	if second := proxy.deliver(t.Context(), d, send); first != second || second.Status != "unknown" || calls != 1 {
		t.Fatal(second, calls)
	}
	prior = ""
	proxy.Authorize = func(context.Context, Delivery) (Endpoint, error) { return Endpoint{}, errors.New("revoked") }
	if proxy.deliver(t.Context(), d, send).Status != "failed" || calls != 1 {
		t.Fatal("revoked")
	}
	s := fixture("mail")
	s.Connections = []Connection{d.Connection}
	p := Plan{Groups: [][]Step{{s}}}
	r, _ := (Docker{}).run(t.Context(), p, nil)
	if r.Steps[0].Reason != "proxy_unavailable" {
		t.Fatal(r)
	}
	p.DryRun = true
	r, _ = (Docker{}).run(t.Context(), p, func(context.Context, Step, map[string][]File) StepResult { return StepResult{Execution: "succeeded"} })
	if r.Execution != "succeeded" || len(r.Steps[0].Receipts) != 0 {
		t.Fatal(r)
	}
}

func TestDockerLifecycle(t *testing.T) {
	for _, warning := range []bool{false, true} {
		base := t.TempDir()
		script := `#!/bin/sh
shift 2
case "$1" in
 image) echo 0 ;;
 create) echo "$3" > "$HOME/name" ;;
 start) echo started > "$HOME/../started" ;;
 wait) echo 0 ;;
 inspect) echo 'exited false 0' ;;
 rm) cat "$HOME/name" ;;
 *) exit 1 ;;
esac`
		if warning {
			script = strings.Replace(script, "create)", "create) echo 'unsupported limit' >&2;", 1)
		}
		if err := os.WriteFile(filepath.Join(base, "docker"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", base+":"+os.Getenv("PATH"))
		released := false
		d := Docker{BaseDir: base, Reserve: func(dir string, n int64) (func() error, error) {
			if n != 8<<20 {
				t.Error(n)
			}
			return func() error { released = true; return nil }, nil
		}}
		r, err := d.Run(t.Context(), Plan{Groups: [][]Step{{fixture("test")}}})
		_, stat := os.Stat(filepath.Join(base, "started"))
		if err != nil || !released || (stat == nil) == warning || (r.Execution == "succeeded") == warning {
			t.Fatal(r, err, stat, released)
		}
	}
}

// HA-AC05: a closed gate (lost lease) starts no further step and stops the plan.
func TestGateStopsNewSteps(t *testing.T) {
	p := Plan{Groups: [][]Step{{fixture("a")}, {fixture("b")}}}
	calls := 0
	open := true
	d := Docker{Gate: func(context.Context) error {
		if !open {
			return context.Canceled
		}
		return nil
	}}
	r, err := d.run(t.Context(), p, func(context.Context, Step, map[string][]File) StepResult {
		calls++
		open = false
		return StepResult{Execution: "succeeded"}
	})
	if err != nil || calls != 1 || r.Steps[0].Execution != "succeeded" || r.Steps[1].Execution != "canceled" || r.Execution != "canceled" {
		t.Fatalf("calls=%d %+v %v", calls, r, err)
	}
}
