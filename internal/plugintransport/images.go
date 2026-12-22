package plugintransport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

func hash(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

var localID = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
var registryPin = regexp.MustCompile(`^([a-z0-9][a-z0-9.-]*[.][a-z0-9-]+(:[0-9]{1,5})?)/[a-z0-9]+([._/-][a-z0-9]+)*@sha256:[a-f0-9]{64}$`)

// Validate the whole set before invoking Docker, including unrelated extras.
func checkImages(job Job, hosts []string) error {
	needed := map[string]bool{}
	for _, g := range job.Plan.Groups {
		for _, s := range g {
			if s.Enabled {
				needed[s.Image] = true
			}
		}
	}
	for _, im := range job.Images {
		if !im.Approved || !needed[im.Reference] {
			return rejected
		}
		delete(needed, im.Reference)
		if localID.MatchString(im.Reference) {
			if len(im.Save) == 0 || hash(im.Save) != im.SaveDigest {
				return rejected
			}
		} else {
			match := registryPin.FindStringSubmatch(im.Reference)
			if match == nil || !slices.Contains(hosts, match[1]) || im.Save != nil || im.SaveDigest != "" {
				return rejected
			}
		}
	}
	if len(needed) != 0 {
		return rejected
	}
	return nil
}

func prepare(ctx context.Context, base string, job Job, hosts []string) error {
	if checkImages(job, hosts) != nil {
		return rejected
	}
	config, err := os.MkdirTemp(base, "docker-config-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(config)
	docker := func(data []byte, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "docker", append([]string{"--config", config}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + config}
		cmd.Stdin = bytes.NewReader(data)
		cmd.WaitDelay = time.Second
		return cmd
	}
	for _, im := range job.Images {
		// Only the trusted worker supplies reviewed Docker save bytes. Never unpack
		// on the runner filesystem and never execute a tag emitted by docker load.
		if im.Save != nil {
			err = docker(im.Save, "load", "--quiet").Run()
		} else {
			err = docker(nil, "pull", "--quiet", im.Reference).Run()
		}
		if err != nil {
			return rejected
		}
		out, err := docker(nil, "image", "inspect", "--format", "{{.Id}}", im.Reference).Output()
		id := strings.TrimSpace(string(out))
		if err != nil || !localID.MatchString(id) || im.Save != nil && id != im.Reference {
			return rejected
		}
	}
	return nil
}
