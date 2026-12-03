package artifacts

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestDirectory(t *testing.T) (*directory, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "objects")
	objects, err := openDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = objects.root.Close() })
	return objects, dir
}

type interruptedReader struct{ reader *strings.Reader }

func (r interruptedReader) Read(b []byte) (int, error) {
	n, err := r.reader.Read(b)
	if err == io.EOF {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}

type brokenStorage struct{ Objects }

func (b brokenStorage) Put(ctx context.Context, key string, r io.Reader) error {
	if err := b.Objects.Put(ctx, key, io.LimitReader(r, 3)); err != nil {
		return err
	}
	return io.ErrShortWrite
}

func TestArtifactStagingChecksBytesAndStorage(t *testing.T) {
	objects, dir := newTestDirectory(t)
	const body = "CI artifact"
	expected := Artifact{SizeBytes: int64(len(body)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body)))}
	s := Service{objects: objects, maxBytes: expected.SizeBytes}
	for _, tc := range []struct {
		name string
		body io.Reader
		want error
	}{
		{"valid", strings.NewReader(body), nil},
		{"digest", strings.NewReader("ci artifact"), errChecksum},
		{"length", strings.NewReader(body[:3]), errChecksum},
		{"interrupted", interruptedReader{strings.NewReader(body[:3])}, errChecksum},
		{"overlimit", strings.NewReader(body + "!"), errTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.stage(t.Context(), upload{Artifact: expected}, tc.name, tc.body); err != tc.want {
				t.Fatalf("stage error %v, want %v", err, tc.want)
			}
		})
	}
	info, err := os.Stat(filepath.Join(dir, "valid"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private object: %v, %v", info, err)
	}
	if err := objects.Put(t.Context(), "valid", strings.NewReader("overwritten")); err == nil {
		t.Fatal("immutable object was overwritten")
	}
	file, size, err := objects.Open(t.Context(), "valid")
	if err != nil {
		t.Fatal(err)
	}
	content, readErr := io.ReadAll(file)
	file.Close()
	if readErr != nil || size != expected.SizeBytes || string(content) != body {
		t.Fatalf("stored content %q (%d): %v", content, size, readErr)
	}
	for range 2 {
		if err := objects.Remove(t.Context(), "valid"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestArtifactPathIsExactRelativeFile(t *testing.T) {
	for _, path := range []string{"", ".", "dist//result", "dist/../result", "/tmp/file", "C:/file", `dist\result`, "dist/name\njson"} {
		if validPath(path) {
			t.Errorf("accepted path %q", path)
		}
	}
	if !validPath("dist/測試 manifest.json") {
		t.Error("rejected a valid repo-relative path")
	}
}
