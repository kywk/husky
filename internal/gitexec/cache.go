package gitexec

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"husky/internal/domain"
)

// Layout under the cache directory, one set per repository and object format:
//
//	<key>.git         bare mirror of the remote branches
//	<key>.use.lock    shared while an operation borrows objects, exclusive to tidy or discard
//	<key>.fetch.lock  exclusive while the mirror is fetching
const (
	mirrorSuffix    = ".git"
	useLockSuffix   = ".use.lock"
	fetchLockSuffix = ".fetch.lock"

	tidyInterval = 24 * time.Hour
	lockRetry    = 50 * time.Millisecond
)

// A cached commit that no remote branch contains may no longer exist remotely.
var errUnadvertised = errors.New("cached commit is not on any remote branch")

// Cache keeps Git objects between operations. Per-operation checkouts borrow
// them through alternates; refs are never read from or written through it.
// Credentials stay in process environments and are never stored in it.
type Cache struct {
	dir string
}

// OpenCache uses dir, creating it when absent. It must be an absolute path to a
// directory that only the current user can access.
func OpenCache(dir string) (*Cache, error) {
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, "\r\n") {
		return nil, errors.New("Git cache directory must be an absolute path")
	}
	dir = filepath.Clean(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create Git cache directory: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("open Git cache directory: %w", err)
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 || !ok || int(owner.Uid) != os.Geteuid() {
		return nil, fmt.Errorf("Git cache directory %s must be owned by the service account with mode 0700", dir)
	}
	return &Cache{dir: dir}, nil
}

// Run tidies the cache at start and then daily until ctx ends.
func (c *Cache) Run(ctx context.Context) error {
	tick := time.NewTicker(tidyInterval)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := c.Tidy(ctx); err != nil && ctx.Err() == nil {
			slog.Error("Git cache maintenance failed", "error", err)
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
	return nil
}

// Tidy repacks each idle mirror. Mirrors in use wait for the next round, and a
// mirror that cannot be repacked is removed so the next operation rebuilds it.
func (c *Cache) Tidy(ctx context.Context) error {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return err
	}
	var failed error
	for _, entry := range entries {
		key, ok := strings.CutSuffix(entry.Name(), mirrorSuffix)
		if !ok || !entry.IsDir() {
			continue
		}
		failed = errors.Join(failed, c.tidy(ctx, filepath.Join(c.dir, key)))
	}
	return failed
}

func (c *Cache) tidy(ctx context.Context, path string) error {
	unlock, ok, err := tryLock(path+useLockSuffix, syscall.LOCK_EX)
	if err != nil || !ok {
		return err
	}
	defer unlock()
	work := checkout{dir: c.dir, env: gitEnv()}
	_, err = work.git(ctx, "--git-dir="+path+mirrorSuffix, "gc", "--quiet", "--prune=now")
	if err == nil || ctx.Err() != nil {
		return ctx.Err()
	}
	slog.Warn("removing Git cache that cannot be repacked", "mirror", path+mirrorSuffix, "error", err)
	return os.RemoveAll(path + mirrorSuffix)
}

// cacheUse is one operation's hold on a repository mirror.
type cacheUse struct {
	path   string // mirror path without suffix
	mirror string // set once the checkout borrows from it
	tried  bool
	final  bool // the outcome must not be retried without the cache
	unlock func()
}

func (c *Cache) use(id domain.RepositoryID, shaLength int) *cacheUse {
	// The key leaves out the project path, so renames keep the same mirror.
	sum := sha256.Sum256(fmt.Appendf(nil, "%q %q %q %d", id.Provider, id.Instance, id.ProjectID, shaLength))
	return &cacheUse{path: filepath.Join(c.dir, hex.EncodeToString(sum[:]))}
}

func (u *cacheUse) release() {
	if u != nil && u.unlock != nil {
		u.unlock()
		u.unlock = nil
	}
}

// discard removes the mirror unless another operation is borrowing from it.
func (u *cacheUse) discard() {
	unlock, ok, err := tryLock(u.path+useLockSuffix, syscall.LOCK_EX)
	if err == nil && ok {
		defer unlock()
		slog.Warn("rebuilding Git cache after it failed an operation", "mirror", u.path+mirrorSuffix)
		err = os.RemoveAll(u.path + mirrorSuffix)
	}
	if err != nil {
		slog.Error("remove Git cache", "mirror", u.path+mirrorSuffix, "error", err)
	}
}

// attachCache fetches the remote branches into the mirror and lends its objects
// to the checkout. While the mirror is being tidied the checkout stays isolated.
func (w checkout) attachCache(ctx context.Context) error {
	u := w.cache
	if u == nil || u.tried {
		return nil
	}
	u.tried = true
	unlock, ok, err := tryLock(u.path+useLockSuffix, syscall.LOCK_SH)
	if err != nil || !ok {
		return err
	}
	u.unlock = unlock
	unlockFetch, err := waitLock(ctx, u.path+fetchLockSuffix)
	if err != nil {
		return err
	}
	defer unlockFetch()

	mirror := u.path + mirrorSuffix
	gitDir := "--git-dir=" + mirror
	if _, err := os.Stat(filepath.Join(mirror, "HEAD")); errors.Is(err, fs.ErrNotExist) {
		format := "sha1"
		if w.shaLength == 64 {
			format = "sha256"
		}
		if _, err := w.git(ctx, "init", "--quiet", "--bare", "--template=", "--initial-branch=husky-cache",
			"--object-format="+format, mirror); err != nil {
			return err
		}
	} else if err != nil {
		return fmt.Errorf("open Git cache: %w", err)
	}
	// The remote URL is passed on each fetch, so it is not stored in the mirror.
	if _, err := w.remoteGit(ctx, gitDir, "-c", "gc.auto=0", "fetch", "--prune", "--no-tags",
		"--no-recurse-submodules", "--no-auto-maintenance", "--no-write-fetch-head",
		"--", w.remote, "+"+headsPrefix+"*:"+headsPrefix+"*"); err != nil {
		return fmt.Errorf("update Git cache: %w", err)
	}
	alternates := filepath.Join(w.dir, ".git", "objects", "info", "alternates")
	if err := os.MkdirAll(filepath.Dir(alternates), 0o700); err != nil {
		return fmt.Errorf("use Git cache: %w", err)
	}
	if err := os.WriteFile(alternates, []byte(filepath.Join(mirror, "objects")+"\n"), 0o600); err != nil {
		return fmt.Errorf("use Git cache: %w", err)
	}
	u.mirror = mirror
	return nil
}

// checkAdvertised keeps results equal to an uncached checkout: a commit that is
// only available because the mirror still holds it must come from the remote.
func (w checkout) checkAdvertised(ctx context.Context, sha string) error {
	if w.cache == nil || w.cache.mirror == "" {
		return nil
	}
	gitDir := "--git-dir=" + w.cache.mirror
	if _, err := w.git(ctx, gitDir, "cat-file", "-e", sha); err != nil {
		return ctx.Err() // The checkout fetched it from the remote itself.
	}
	refs, err := w.git(ctx, gitDir, "for-each-ref", "--count=1", "--contains="+sha, headsPrefix)
	if err != nil {
		return err
	}
	if refs == "" {
		return errUnadvertised
	}
	return nil
}

func tryLock(path string, how int) (unlock func(), ok bool, err error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("open Git cache lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), how|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("lock Git cache: %w", err)
	}
	return func() { _ = file.Close() }, true, nil
}

func waitLock(ctx context.Context, path string) (func(), error) {
	for {
		unlock, ok, err := tryLock(path, syscall.LOCK_EX)
		if err != nil || ok {
			return unlock, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(lockRetry):
		}
	}
}
