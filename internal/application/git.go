// Package application assembles the API and worker from the same board bindings.
package application

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"strings"

	"husky/internal/domain"
	"husky/internal/gitexec"
	"husky/internal/provider"
	"husky/internal/secrets"
	"husky/internal/server"
	"husky/internal/store"
)

// The cache is off unless HUSKY_GIT_CACHE_DIR names a private directory.
func useGitCache(process *server.Worker, git *gitexec.Executor) error {
	dir := os.Getenv("HUSKY_GIT_CACHE_DIR")
	if dir == "" {
		return nil
	}
	cache, err := gitexec.OpenCache(dir)
	if err != nil {
		return fmt.Errorf("HUSKY_GIT_CACHE_DIR: %w", err)
	}
	git.UseCache(cache)
	return process.RegisterJob("git-cache-maintenance", cache.Run)
}

// Resolve the project's current path by its stable GitLab ID so that a rename
// or reuse of an old namespace cannot direct a push to the wrong repository.
func newGitExecutor(db *store.Store, repositories provider.Repository) *gitexec.Executor {
	return gitexec.New(func(ctx context.Context, id domain.RepositoryID) (gitexec.Repository, error) {
		binding, err := db.BindingByRepository(ctx, id)
		if err != nil {
			return gitexec.Repository{}, err
		}
		if err := secrets.CheckGitLabURL(binding.Connection.BaseURL); err != nil {
			return gitexec.Repository{}, err
		}
		current, err := repositories.GetRepository(ctx, id)
		if err != nil {
			return gitexec.Repository{}, err
		}
		if current.RepositoryID != id || current.Path == "" || current.Path == "." || current.Path == ".." ||
			path.Clean(current.Path) != current.Path || strings.HasPrefix(current.Path, "/") || strings.HasPrefix(current.Path, "../") {
			return gitexec.Repository{}, errors.New("GitLab returned an invalid project path")
		}
		remote, err := url.JoinPath(binding.Connection.BaseURL, current.Path+".git")
		if err != nil {
			return gitexec.Repository{}, err
		}
		access, err := db.ResolveGitLabAccess(ctx, binding.Connection)
		if err != nil {
			return gitexec.Repository{}, err
		}
		return gitexec.Repository{
			Remote: remote, HTTPToken: access.Token, SkipTLSVerify: access.SkipTLSVerify,
			BaseRef:              "refs/heads/" + binding.Settings.BaseBranch,
			TicketBranchPatterns: binding.Settings.TicketBranchPatterns(),
			AuthorizeSuccessRef: func(ctx context.Context, update provider.RefUpdate) error {
				return db.AuthorizeSuccessRef(ctx, binding.Board.ID, update)
			},
		}, nil
	})
}
