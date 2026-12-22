package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecoveryLockAndInvalidOwner(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "husky-abandoned")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	lock, err := recoverRunner(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := recoverRunner(t.Context(), base); err == nil {
		other.Close()
		t.Fatal("second runner acquired lock")
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, ".runner-owner")
	if err := os.WriteFile(marker, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", base)
	if _, err := recoverRunner(t.Context(), base); err == nil || err.Error() != "invalid recovery marker" {
		t.Fatalf("unexpected error %v", err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	again, err := recoverRunner(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
}

func TestRecoveryRefusesUnverifiedMount(t *testing.T) {
	base := t.TempDir()
	t.Setenv("PATH", base)
	script := `#!/bin/sh
case "$1" in
 ps) echo synthetic ;;
 inspect) echo "true $HOME/wrong" ;;
 *) echo unexpected > "$HOME/unexpected"; exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(base, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := reclaim(t.Context(), base, "husky-test"); err == nil || err.Error() != "cannot verify orphan ownership" {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "unexpected")); !os.IsNotExist(err) {
		t.Fatal("unverified container removal attempted")
	}
}
