package pluginsource

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
)

const maxBytes = 256 << 20

func safe(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.ContainsFunc(name, unicode.IsControl) || (len(name) >= 2 && name[1] == ':') || strings.ContainsAny(name, "\\\x00") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

// Populate a fresh private subtree. Never follow links left by an older attempt.
func populate(dir, name string, fill func(*os.Root) error) error {
	dst := filepath.Join(dir, name)
	if err := os.Mkdir(dst, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dst)
	if err == nil {
		err = errors.Join(fill(root), root.Close())
		// The worker keeps the parent private. Allow the non-root runner to
		// traverse the subtree when it is bind-mounted separately.
		if err == nil {
			err = os.Chmod(dst, 0755)
		}
	}
	if err != nil {
		return errors.Join(err, os.RemoveAll(dst))
	}
	return nil
}

func write(root *os.Root, name string, b []byte, mode fs.FileMode) error {
	if !safe(name) {
		return ErrEvidence
	}
	if err := root.MkdirAll(path.Dir(name), 0755); err != nil {
		return err
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}

type entry struct{ ID, Path, Type, Mode string }

func (g project) source(ctx context.Context, sha string, root *os.Root) error {
	entries, err := pages[entry](ctx, g, "/repository/tree?recursive=true&ref="+sha)
	if err != nil {
		return err
	}
	left := int64(maxBytes)
	for _, item := range entries {
		if !safe(item.Path) {
			return ErrEvidence
		}
		if item.Type == "tree" && item.Mode == "040000" {
			continue
		}
		if item.Type != "blob" || !validSHA(item.ID) || (item.Mode != "100644" && item.Mode != "100755") {
			return ErrEvidence
		}
		data, _, err := g.get(ctx, "/repository/blobs/"+item.ID+"/raw", left)
		if err != nil {
			return err
		}
		left -= int64(len(data))
		if bytes.HasPrefix(data, []byte("version https://git-lfs.github.com/spec/")) {
			return ErrEvidence
		}
		// Git blob IDs include the object header, unlike attachment SHA-256.
		h := sha1.New()
		if len(item.ID) == 64 {
			h = sha256.New()
		}
		fmt.Fprintf(h, "blob %d%c", len(data), 0)
		h.Write(data)
		if fmt.Sprintf("%x", h.Sum(nil)) != item.ID {
			return ErrEvidence
		}
		mode := fs.FileMode(0444)
		if item.Mode == "100755" {
			mode = 0555
		}
		if err = write(root, item.Path, data, mode); err != nil {
			return err
		}
	}
	return nil
}

const attachmentSQL = `SELECT coalesce(object_key::text,''),size_bytes,sha256,
 state='available' AND received_at<=statement_timestamp() AND expires_at>statement_timestamp()
 AND board_id::text=$3 AND run_id::text=$4 AND candidate_id::text=$5 AND target_id=$6
 AND pipeline_id=$7 AND candidate_sha=$8 AND job_id=$9
 FROM deployment_artifacts WHERE operation_id=$1 AND path=$2`

func (r Reader) attachment(ctx context.Context, x record, j job, name string, left int64) ([]byte, error) {
	rows, err := r.DB.Pool().Query(ctx, attachmentSQL, x.AttemptID, name, x.BoardID, x.SourceRunID, x.candidate, x.TargetID, x.PipelineID, x.SHA, j.ID.String())
	if err != nil {
		return nil, err
	}
	type receipt struct {
		key   string
		size  int64
		hash  string
		valid bool
	}
	a, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (receipt, error) {
		var a receipt
		err := row.Scan(&a.key, &a.size, &a.hash, &a.valid)
		return a, err
	})
	if err != nil {
		return nil, err
	}
	if !a.valid || a.size < 0 || a.size > left || !filepath.IsAbs(r.ArtifactDir) || !safe(a.key) {
		return nil, ErrEvidence
	}
	return readObject(r.ArtifactDir, a.key, a.size, a.hash)
}

func readObject(dir, key string, size int64, hash string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrEvidence
	}
	defer root.Close()
	st, err := root.Lstat(key)
	if err != nil || !st.Mode().IsRegular() || st.Size() != size {
		return nil, ErrEvidence
	}
	f, err := root.Open(key)
	if err != nil {
		return nil, ErrEvidence
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, size+1))
	if err != nil || int64(len(data)) != size || fmt.Sprintf("%x", sha256.Sum256(data)) != hash {
		return nil, ErrEvidence
	}
	return data, nil
}

func (r Reader) prepare(ctx context.Context, e Event, in Inputs, dir string) error {
	if !filepath.IsAbs(dir) || (in.SourceMode != "" && in.SourceMode != "none" && in.SourceMode != "sha") {
		return ErrEvidence
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 {
		return ErrEvidence
	}
	x, err := r.lookup(ctx, e)
	if err != nil {
		return err
	}
	if e.SHA != x.SHA || e.TargetID != x.TargetID || e.PipelineID != x.PipelineID {
		return ErrEvidence
	}
	if in.SourceMode != "sha" && len(in.Paths) == 0 {
		return nil
	}
	g, err := r.gitlab(ctx, x)
	if err != nil {
		return err
	}
	if in.SourceMode == "sha" {
		if err = populate(dir, "source", func(root *os.Root) error { return g.source(ctx, e.SHA, root) }); err != nil {
			return err
		}
	}
	if len(in.Paths) == 0 {
		return nil
	}
	err = populate(dir, "artifacts", func(root *os.Root) error {
		if in.Job == "" {
			in.Job = x.config.CI.JobName()
		}
		if in.Job == "" {
			return ErrEvidence
		}
		j, err := g.finalJob(ctx, x, in.Job)
		if err != nil {
			return err
		}
		left := int64(maxBytes)
		for _, name := range in.Paths {
			if !safe(name) {
				return ErrEvidence
			}
			b, err := r.attachment(ctx, x, j, name, left)
			if errors.Is(err, pgx.ErrNoRows) {
				b, err = g.artifact(ctx, j, name, left)
			}
			if err != nil {
				return err
			}
			left -= int64(len(b))
			if err = write(root, name, b, 0444); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && in.SourceMode == "sha" {
		return errors.Join(err, os.RemoveAll(filepath.Join(dir, "source")))
	}
	return err
}
