package artifacts

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Objects stores private, immutable objects under server-generated keys. Put
// must finish durably before returning. Remove is idempotent, including after a
// partial Put. The ledger owns the visibility and lifetime of every key.
type Objects interface {
	Put(context.Context, string, io.Reader) error
	Open(context.Context, string) (io.ReadCloser, int64, error)
	Remove(context.Context, string) error
}

type directory struct{ root *os.Root }

func openDirectory(path string) (*directory, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("HUSKY_ARTIFACT_DIRECTORY must be absolute")
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return nil, err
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
	return &directory{root: root}, nil
}

func (d *directory) Put(ctx context.Context, key string, src io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := d.root.OpenFile(key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, src)
	if copyErr != nil {
		return errors.Join(copyErr, f.Close())
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	return d.sync()
}

func (d *directory) Open(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	f, err := d.root.Open(key)
	if err != nil {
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

func (d *directory) Remove(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := d.root.Remove(key); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return d.sync()
}

func (d *directory) sync() error {
	f, err := d.root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
