package gitexec

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const inputRefPrefix = "refs/husky-input/"

type checkout struct {
	dir       string
	remote    string
	env       []string
	remoteEnv []string
	secrets   []string
	shaLength int
	cache     *cacheUse // nil for a fully isolated checkout
}

func newCheckout(ctx context.Context, repo Repository, shaLength int) (checkout, error) {
	if !filepath.IsAbs(repo.Remote) && !strings.Contains(repo.Remote, ":") {
		return checkout{}, errors.New("Git remote must be a URL, SSH address, or absolute path")
	}
	remoteEnv, secrets, err := gitHTTPConfig(repo)
	if err != nil {
		return checkout{}, err
	}
	dir, err := os.MkdirTemp("", "husky-git-")
	if err != nil {
		return checkout{}, fmt.Errorf("create isolated Git checkout: %w", err)
	}
	w := checkout{dir: dir, remote: repo.Remote, env: gitEnv(), remoteEnv: remoteEnv, secrets: secrets, shaLength: shaLength}
	format := "sha1"
	if shaLength == 64 {
		format = "sha256"
	}
	if _, err := w.git(ctx, "init", "--quiet", "--template=", "--initial-branch=husky-build", "--object-format="+format); err != nil {
		w.close()
		return checkout{}, err
	}
	return w, nil
}

func (w checkout) close() {
	_ = os.RemoveAll(w.dir)
	w.cache.release()
}

func (w checkout) remoteGit(ctx context.Context, args ...string) (string, error) {
	w.env = slices.Concat(w.env, w.remoteEnv)
	return w.git(ctx, args...)
}

func gitEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case "GIT_ASKPASS", "GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT", "GIT_SSL_CAINFO", "GIT_SSL_CAPATH":
			env = append(env, entry)
		default:
			if !strings.HasPrefix(name, "GIT_") && name != "LC_ALL" {
				env = append(env, entry)
			}
		}
	}
	return append(env,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_ATTR_NOSYSTEM=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Husky", "GIT_AUTHOR_EMAIL=husky@localhost",
		"GIT_COMMITTER_NAME=Husky", "GIT_COMMITTER_EMAIL=husky@localhost", "LC_ALL=C",
	)
}

func (w checkout) git(ctx context.Context, args ...string) (string, error) {
	config := []string{"-c", "core.attributesFile=" + os.DevNull, "-c", "protocol.ext.allow=never"}
	cmd := exec.CommandContext(ctx, "git", append(config, args...)...)
	cmd.Dir = w.dir
	cmd.Env = w.env
	cmd.WaitDelay = 2 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return string(stdout), ctx.Err()
		}
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			for _, secret := range w.secrets {
				detail = strings.ReplaceAll(detail, secret, "[redacted]")
			}
			return string(stdout), fmt.Errorf("git %s: %s: %w", args[0], detail, err)
		}
		return string(stdout), fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(stdout), nil
}

func exitCode(err error, code int) bool {
	var exited *exec.ExitError
	return errors.As(err, &exited) && exited.ExitCode() == code
}

func validSHA(sha string, length int) bool {
	if len(sha) != length || (length != 40 && length != 64) || strings.Trim(sha, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(sha)
	return err == nil
}

func (w checkout) fetch(ctx context.Context, refspec string) error {
	if err := w.attachCache(ctx); err != nil {
		return err
	}
	_, err := w.remoteGit(ctx, "fetch", "--no-tags", "--no-recurse-submodules", "--no-auto-maintenance",
		"--no-write-fetch-head", "--", w.remote, refspec)
	return err
}

func (w checkout) fetchHeads(ctx context.Context) error {
	return w.fetch(ctx, "+"+headsPrefix+"*:"+inputRefPrefix+"*")
}

func (w checkout) hasBranch(ctx context.Context, ref string) (bool, error) {
	if !strings.HasPrefix(ref, headsPrefix) {
		return false, fmt.Errorf("expected a full branch ref, got %q", ref)
	}
	if err := w.checkRef(ctx, ref); err != nil {
		return false, err
	}
	sha, err := w.inputSHA(ctx, ref)
	return sha != "", err
}

func (w checkout) inputSHA(ctx context.Context, ref string) (string, error) {
	local := inputRefPrefix + strings.TrimPrefix(ref, headsPrefix)
	out, err := w.git(ctx, "for-each-ref", "--format=%(objectname)%09%(refname)", "--", local)
	return refSHA(out, local), err
}

func (w checkout) ensureCommit(ctx context.Context, sha string) error {
	if err := w.attachCache(ctx); err != nil {
		return err
	}
	kind, err := w.git(ctx, "cat-file", "-t", sha)
	if err != nil {
		if fetchErr := w.fetch(ctx, sha); fetchErr != nil {
			// Some servers require fetching the branch that contains the commit.
			if headsErr := w.fetchHeads(ctx); headsErr != nil {
				return fmt.Errorf("fetch commit %s: %w", sha, errors.Join(fetchErr, headsErr))
			}
			if commitErr := w.checkCommit(ctx, sha); commitErr != nil {
				return fmt.Errorf("fetch commit %s: %w", sha, errors.Join(fetchErr, commitErr))
			}
			return nil
		}
		return w.checkCommit(ctx, sha)
	}
	if err := checkCommitType(sha, kind); err != nil {
		return err
	}
	return w.checkAdvertised(ctx, sha)
}

func (w checkout) checkCommit(ctx context.Context, sha string) error {
	kind, err := w.git(ctx, "cat-file", "-t", sha)
	if err != nil {
		return fmt.Errorf("read commit %s: %w", sha, err)
	}
	return checkCommitType(sha, kind)
}

func checkCommitType(sha, kind string) error {
	if strings.TrimSpace(kind) != "commit" {
		return fmt.Errorf("object %s is not a commit", sha)
	}
	return nil
}
