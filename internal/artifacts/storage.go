package artifacts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Objects stores private, immutable objects under server-generated keys. Put
// must finish durably before returning. Remove is idempotent, including after a
// partial Put. The ledger owns the visibility and lifetime of every key.
type Objects interface {
	Put(context.Context, string, io.Reader) error
	Open(context.Context, string) (io.ReadCloser, int64, error)
	Remove(context.Context, string) error
}

// rootMarker is placed by operators in the shared root. Its content must equal
// HUSKY_ARTIFACT_ROOT_ID on every replica, so an empty or wrong mount is
// detected instead of being mistaken for a store whose files were deleted.
const rootMarker = ".husky-artifact-root"

var errRootMismatch = errors.New("artifact root marker missing or different")

type directory struct {
	root   *os.Root
	rootID string // empty keeps the single-node behaviour without a marker
}

func openDirectory(path string) (*directory, error) { return openRoot(path, "") }

// openRoot opens the artifact root. With a root ID the directory must already
// exist with a matching marker: it is never created, so an unmounted share
// fails closed.
func openRoot(path, rootID string) (*directory, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("HUSKY_ARTIFACT_DIRECTORY must be absolute")
	}
	if rootID == "" {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, err
		}
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || info.Mode().Perm()&0077 != 0 {
		_ = root.Close()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("HUSKY_ARTIFACT_DIRECTORY must be private to the service account (0700)")
	}
	d := &directory{root: root, rootID: rootID}
	if err := d.verify(); err != nil {
		_ = root.Close()
		return nil, err
	}
	return d, nil
}

// verify rereads the marker through the open handle. A remount underneath the
// path, or a missing share, no longer matches.
func (d *directory) verify() error {
	if d.rootID == "" {
		return nil
	}
	f, err := d.root.Open(rootMarker)
	if err != nil {
		return fmt.Errorf("%w: %v", errRootMismatch, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 256))
	if err != nil || strings.TrimSpace(string(data)) != d.rootID {
		return errRootMismatch
	}
	return nil
}

// Put writes to <key>.partial, syncs, then renames within the same directory,
// so a reader never sees a partial object under its final key.
func (d *directory) Put(ctx context.Context, key string, src io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := d.verify(); err != nil {
		return err
	}
	partial := key + ".partial"
	f, err := d.root.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, src)
	if copyErr != nil {
		return errors.Join(copyErr, f.Close(), d.root.Remove(partial))
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return errors.Join(err, d.root.Remove(partial))
	}
	if _, err := d.root.Stat(key); err == nil {
		return errors.Join(fs.ErrExist, d.root.Remove(partial))
	}
	if err := d.root.Rename(partial, key); err != nil {
		return errors.Join(err, d.root.Remove(partial))
	}
	return d.sync()
}

func (d *directory) Open(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	f, err := d.root.Open(key)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if rootErr := d.verify(); rootErr != nil {
				return nil, 0, rootErr
			}
		}
		return nil, 0, err
	}
	stat, err := f.Stat()
	if err == nil && !stat.Mode().IsRegular() {
		err = errors.New("artifact object is not a regular file")
	}
	if err != nil {
		return nil, 0, errors.Join(err, f.Close())
	}
	return f, stat.Size(), nil
}

// Remove deletes the object and any partial write. It refuses to act on a
// root that no longer verifies.
func (d *directory) Remove(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := d.verify(); err != nil {
		return err
	}
	for _, name := range []string{key + ".partial", key} {
		if err := d.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return d.sync()
}

// Exists reports whether the object is visible on a verified root.
func (d *directory) Exists(ctx context.Context, key string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := d.verify(); err != nil {
		return false, err
	}
	_, err := d.root.Stat(key)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

const probeDir = ".husky-probes"

// writeProbe records a fresh nonce for this replica in the shared root.
func (d *directory) writeProbe(replica string) (string, error) {
	if err := d.verify(); err != nil {
		return "", err
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	nonce := hex.EncodeToString(buf)
	if err := d.root.MkdirAll(probeDir, 0700); err != nil {
		return "", err
	}
	name := probeDir + "/" + replica
	tmp := name + ".partial"
	if err := d.root.WriteFile(tmp, []byte(nonce), 0600); err != nil {
		return "", err
	}
	if err := d.root.Rename(tmp, name); err != nil {
		return "", err
	}
	return nonce, d.sync()
}

func (d *directory) readProbe(replica string) (string, error) {
	data, err := d.root.ReadFile(probeDir + "/" + replica)
	return strings.TrimSpace(string(data)), err
}

func (d *directory) sync() error {
	f, err := d.root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
