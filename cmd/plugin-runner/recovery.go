package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var ownerName = regexp.MustCompile("^husky-[0-9a-f]{32}$")

// The private directory lock lives until the runner stops. A marker is created
// before mounting or issuing docker create, outside the container's mounts.
func recoverRunner(ctx context.Context, base string) (*os.File, error) {
	lock, err := os.Open(base)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, err
	}
	dirs, err := os.ReadDir(base)
	if err == nil {
		for _, dir := range dirs {
			if !dir.IsDir() || !strings.HasPrefix(dir.Name(), "husky-") {
				continue
			}
			path := filepath.Join(base, dir.Name())
			owner, e := os.ReadFile(filepath.Join(path, ".runner-owner"))
			if os.IsNotExist(e) {
				continue
			}
			if e != nil || !ownerName.Match(owner) {
				err = errors.New("invalid recovery marker")
				break
			}
			if err = reclaim(ctx, path, string(owner)); err != nil {
				break
			}
		}
	}
	if err != nil {
		lock.Close()
		return nil, err
	}
	return lock, nil
}

func reclaim(parent context.Context, path, name string) error {
	ctx, stop := context.WithTimeout(parent, 30*time.Second)
	defer stop()
	docker := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "docker", args...)
		cmd.Env = []string{"HOME=" + path, "PATH=" + os.Getenv("PATH")}
		data, err := cmd.Output()
		return strings.TrimSpace(string(data)), err
	}
	id, err := docker("ps", "-aq", "--no-trunc", "--filter", "name=^/"+name+"$")
	if err != nil {
		return err
	}
	output := filepath.Join(path, "output")
	if id != "" {
		info, err := docker("inspect", "--format", `{{index .Config.Labels "husky.pluginrunner"}} {{range .Mounts}}{{if eq .Destination "/husky/output"}}{{.Source}}{{end}}{{end}}`, id)
		if err != nil || info != "true "+output {
			return errors.New("cannot verify orphan ownership")
		}
		if _, err = docker("rm", "-f", id); err != nil {
			return err
		}
	}
	// Never recurse through an unexpected mount. Runner paths must not
	// require mountinfo escaping.
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil || strings.ContainsAny(path, " \t\n\\") {
		return errors.New("cannot verify mounts")
	}
	for _, line := range strings.Split(string(mounts), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || !strings.HasPrefix(fields[4], path+"/") {
			continue
		}
		if fields[4] != output || !strings.Contains(line, " - tmpfs tmpfs ") {
			return errors.New("unexpected runner mount")
		}
		if err = syscall.Unmount(output, 0); err != nil {
			return err
		}
	}
	return os.RemoveAll(path)
}
