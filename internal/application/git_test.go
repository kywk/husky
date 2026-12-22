package application

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"husky/internal/gitexec"
	"husky/internal/server"
)

func TestGitCacheRegistration(t *testing.T) {
	worker := server.NewWorker()
	executor := new(gitexec.Executor)
	t.Setenv("HUSKY_GIT_CACHE_DIR", "")
	if err := useGitCache(worker, executor); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUSKY_GIT_CACHE_DIR", "relative")
	if err := useGitCache(worker, executor); err == nil {
		t.Fatal("accepted relative cache")
	}
	t.Setenv("HUSKY_GIT_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
	if err := useGitCache(worker, executor); err != nil {
		t.Fatal(err)
	}
	if err := useGitCache(worker, executor); err == nil {
		t.Fatal("maintenance job missing or registered twice")
	}
}

func TestRegisterRoutesAndJobs(t *testing.T) {
	_, db := testStore(t)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "HUSKY_") {
			t.Setenv(name, "")
		}
	}
	srv, err := server.New(db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: adminToken})
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterRoutes(srv, db); err != nil {
		t.Fatal(err)
	}
	worker := server.NewWorker()
	if err := RegisterJobs(worker, db); err != nil {
		t.Fatal(err)
	}
	if err := RegisterJobs(worker, db); err == nil {
		t.Fatal("duplicate job registration accepted")
	}
}
