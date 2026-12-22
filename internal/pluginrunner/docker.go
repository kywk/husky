package pluginrunner

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ReserveTmpfs requires a local Linux daemon sharing the runner mount namespace.
func ReserveTmpfs(dir string, bytes int64) (func() error, error) {
	if runtime.GOOS != "linux" || bytes <= 0 {
		return nil, invalid
	}
	opts := fmt.Sprintf("nodev,nosuid,noexec,size=%d,nr_inodes=8192,mode=1777", bytes)
	if err := exec.Command("mount", "-t", "tmpfs", "-o", opts, "tmpfs", dir).Run(); err != nil {
		return nil, err
	}
	return func() error { return exec.Command("umount", dir).Run() }, nil
}

func createArgs(s Step, name, output string, inputs map[string]string) []string {
	argv, _ := argv(s)
	args := []string{"create", "--name", name, "--label", "husky.pluginrunner=true", "--pull=never", "--network=none", "--read-only", "--user=65534:65534", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--no-healthcheck", "--pids-limit=128", "--ipc=none", "--log-driver=none",
		fmt.Sprintf("--cpus=%.3f", float64(s.CPUMillis)/1000), fmt.Sprintf("--memory=%dm", s.MemoryMiB), fmt.Sprintf("--memory-swap=%dm", s.MemoryMiB),
		"--ulimit=fsize=67108864:67108864", "--env=TMPDIR=/husky/tmp",
		fmt.Sprintf("--tmpfs=/husky/tmp:rw,noexec,nosuid,nodev,size=%dm,mode=1777", s.ScratchMiB/2),
		"--mount=type=bind,src=" + output + ",dst=/husky/output,bind-recursive=disabled"}
	for key, path := range inputs {
		args = append(args, "--mount=type=bind,src="+path+",dst=/husky/"+key+",readonly,bind-recursive=disabled")
	}
	args = append(args, "--entrypoint="+argv[0], s.Image)
	return append(args, argv[1:]...)
}

func (d Docker) execute(ctx context.Context, s Step, inputs map[string][]File) (r StepResult) {
	r = StepResult{Execution: "failed", Reason: "isolation_unavailable"}
	base, err := filepath.EvalSymlinks(d.BaseDir)
	if err != nil || !filepath.IsAbs(base) || strings.ContainsAny(base, ",\"\r\n") || d.Reserve == nil {
		return
	}
	work, err := os.MkdirTemp(base, "husky-")
	if err != nil {
		return
	}
	output := filepath.Join(work, "output")
	keep := false
	defer func() {
		if !keep && os.RemoveAll(work) != nil {
			r.Warnings = append(r.Warnings, "cleanup_failed")
		}
	}()
	var random [16]byte
	rand.Read(random[:])
	name := "husky-" + hex.EncodeToString(random[:])
	if os.WriteFile(filepath.Join(work, ".runner-owner"), []byte(name), 0600) != nil {
		return
	}
	paths, err := stageInputs(work, inputs)
	if err != nil {
		r.Reason = "invalid_input"
		return
	}
	if os.Mkdir(output, 0700) != nil {
		return
	}
	release, err := d.Reserve(output, int64(s.ScratchMiB-s.ScratchMiB/2)<<20)
	if err != nil {
		return
	}
	if release == nil {
		keep = true
		return
	}
	defer func() {
		if !keep && release() != nil {
			keep = true
			r.Warnings = append(r.Warnings, "cleanup_failed")
		}
	}()
	// Empty client config prevents Docker proxy credentials from entering the image.
	config := filepath.Join(work, "config")
	if os.Mkdir(config, 0700) != nil {
		return
	}
	docker := dockerCommand(work, config)
	defer func() {
		if ctx.Err() != nil && r.Execution == "failed" {
			r.Execution = interrupted(ctx)
			r.Reason = ""
		}
	}()
	volumes, err := docker(ctx, "image", "inspect", "--format", "{{if .Config.Volumes}}1{{else}}0{{end}}", s.Image)
	if err != nil || volumes != "0" {
		return
	}
	remove := func() bool {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		removed, err := docker(cleanup, "rm", "-f", name)
		return err == nil && removed == name
	}
	if _, err = docker(ctx, createArgs(s, name, output, paths)...); err != nil {
		r.Reason = "create_failed"
		if !remove() {
			keep = true
			r.Execution = "unknown"
			r.Reason = "cleanup_unconfirmed"
		}
		return
	}
	state, err := docker.run(ctx, name)
	if !remove() {
		keep = true
		return StepResult{Execution: "unknown", Reason: "cleanup_unconfirmed"}
	}
	if ctx.Err() != nil {
		return StepResult{Execution: interrupted(ctx)}
	}
	return containerResult(output, s, state, err)
}

func containerResult(output string, s Step, state string, err error) StepResult {
	r := StepResult{Execution: "failed", Reason: "isolation_unavailable"}
	fields := strings.Fields(state)
	if err != nil || len(fields) != 3 || fields[0] != "exited" || fields[1] != "false" {
		r.Reason = "container_failed"
		return r
	}
	code, err := strconv.Atoi(fields[2])
	if err != nil {
		return r
	}
	return collect(output, s, code)
}

func stageInputs(work string, inputs map[string][]File) (map[string]string, error) {
	paths := map[string]string{}
	for key, files := range inputs {
		paths[key] = filepath.Join(work, key)
		if err := stage(paths[key], files); err != nil {
			return nil, err
		}
	}
	return paths, nil
}

type dockerCLI func(context.Context, ...string) (string, error)

func dockerCommand(work, config string) dockerCLI {
	return func(c context.Context, args ...string) (string, error) {
		cmd := exec.CommandContext(c, "docker", append([]string{"--config", config}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + work}
		cmd.WaitDelay = time.Second
		var warnings bytes.Buffer
		if args[0] == "create" || args[0] == "start" {
			cmd.Stderr = &warnings
		}
		data, err := cmd.Output()
		// The daemon may warn and silently discard unsupported resource limits.
		if warnings.Len() != 0 && err == nil {
			return "", invalid
		}
		return strings.TrimSpace(string(data)), err
	}
}

func (docker dockerCLI) run(ctx context.Context, name string) (string, error) {
	_, err := docker(ctx, "start", name)
	var state string
	if err == nil {
		_, err = docker(ctx, "wait", name)
	}
	if err == nil {
		state, err = docker(ctx, "inspect", "--format", "{{.State.Status}} {{.State.OOMKilled}} {{.State.ExitCode}} {{.State.Error}}", name)
	}
	return state, err
}
