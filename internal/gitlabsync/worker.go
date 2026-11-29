package gitlabsync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"husky/internal/domain"
	"husky/internal/gitlab"
	"husky/internal/provider"
	"husky/internal/store"
)

const (
	branchPrefix = "refs/heads/"
	pollInterval = time.Second
	workTimeout  = 2 * time.Minute
	leaseTime    = workTimeout + 30*time.Second
)

type Worker struct {
	db         *store.Store
	repository provider.Repository
	wake       store.WakePipeline
}

func NewWorker(db *store.Store, repository provider.Repository, wake store.WakePipeline) *Worker {
	return &Worker{db: db, repository: repository, wake: wake}
}

func (w *Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := w.RunOnce(ctx); err != nil && ctx.Err() == nil {
			slog.Error("GitLab synchronization failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
	return nil
}

// RunOnce performs at most one due event or scan per GitLab board.
func (w *Worker) RunOnce(ctx context.Context) error {
	bindings, err := w.db.ListBindings(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, binding := range bindings {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if binding.Board.Repository.Provider != "gitlab" {
			continue
		}
		if err := w.runBoard(ctx, binding); err != nil && !errors.Is(err, store.ErrGitLabSyncLeaseLost) {
			failures = append(failures, fmt.Errorf("board %s: %w", binding.Board.ID, err))
		}
	}
	return errors.Join(failures...)
}

func (w *Worker) runBoard(ctx context.Context, binding store.Binding) error {
	work, err := w.db.ClaimGitLabSync(ctx, binding, w.wake != nil, leaseTime)
	if err != nil || work == nil {
		return err
	}
	var changes []store.GitLabBranchChange
	if work.Event.Kind != provider.EventCI {
		remote, cancel := context.WithTimeout(ctx, workTimeout)
		changes, err = w.branchChanges(remote, *work)
		cancel()
	}
	if err == nil {
		err = w.db.FinishGitLabSync(ctx, *work, changes, w.wake)
	}
	if err == nil || ctx.Err() != nil || errors.Is(err, store.ErrGitLabSyncLeaseLost) {
		return err
	}
	return errors.Join(err, w.db.FailGitLabSync(ctx, *work, err.Error()))
}

type branchRules struct {
	base    string
	glob    string
	key     *regexp.Regexp
	managed map[string]bool
}

func (r branchRules) matches(ref string) bool {
	branch, ok := strings.CutPrefix(ref, branchPrefix)
	if !ok || branch == r.base || gitlab.IsManagedBranch(ref) || r.managed[ref] {
		return false
	}
	match, _ := path.Match(r.glob, branch)
	return match
}

func (r branchRules) ticket(ref string) string {
	match := r.key.FindStringSubmatch(strings.TrimPrefix(ref, branchPrefix))
	if len(match) > 1 {
		return match[1]
	}
	if len(match) == 1 {
		return match[0]
	}
	return ""
}

func (w *Worker) branchChanges(ctx context.Context, work store.GitLabSyncWork) ([]store.GitLabBranchChange, error) {
	settings := work.Binding.Settings
	if _, err := path.Match(settings.TicketBranchPattern, ""); err != nil {
		return nil, fmt.Errorf("invalid GitLab ticket branch pattern: %w", err)
	}
	key, err := regexp.Compile(settings.TicketKeyPattern)
	if err != nil {
		return nil, fmt.Errorf("invalid GitLab ticket key pattern: %w", err)
	}
	managed, err := w.db.DeploymentSuccessRefs(ctx, work.Binding.Board.ID)
	if err != nil {
		return nil, err
	}
	rules := branchRules{base: settings.BaseBranch, glob: settings.TicketBranchPattern, key: key, managed: managed}
	repo := work.Binding.Board.Repository.RepositoryID
	if work.Event.Kind == provider.EventBranchPush {
		if !rules.matches(work.Event.Ref) {
			return nil, nil
		}
		change, err := w.readBranch(ctx, repo, work.Event.Ref, rules)
		if err != nil {
			return nil, err
		}
		return []store.GitLabBranchChange{change}, nil
	}
	return w.scanBranches(ctx, work.Binding, rules)
}

func (w *Worker) scanBranches(ctx context.Context, binding store.Binding, rules branchRules) ([]store.GitLabBranchChange, error) {
	repo := binding.Board.Repository.RepositoryID
	listed := make(map[string]string)
	cursors := make(map[string]bool)
	for cursor := ""; ; {
		if cursors[cursor] {
			return nil, errors.New("GitLab branch scan repeated a pagination cursor")
		}
		cursors[cursor] = true
		page, err := w.repository.ListBranches(ctx, repo, cursor)
		if err != nil {
			return nil, fmt.Errorf("list GitLab branches: %w", err)
		}
		for _, branch := range page.Branches {
			if !rules.matches(branch.Ref) {
				continue
			}
			if branch.SHA == "" || listed[branch.Ref] != "" {
				return nil, errors.New("GitLab branch scan returned an invalid or repeated branch")
			}
			listed[branch.Ref] = branch.SHA
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	current, err := w.db.GitLabCardBranches(ctx, binding.Board.ID)
	if err != nil {
		return nil, err
	}
	var refs []string
	for ref, sha := range listed {
		card := current[ref]
		if !card.Archived && (!card.Present || card.SHA != sha) {
			refs = append(refs, ref)
		}
	}
	for ref, card := range current {
		if card.Present && !card.Archived && rules.matches(ref) && listed[ref] == "" {
			refs = append(refs, ref)
		}
	}
	sort.Strings(refs)
	changes := make([]store.GitLabBranchChange, 0, len(refs))
	for _, ref := range refs {
		// GitLab may serve cached list data. Recheck every proposed change with a
		// direct ref lookup after reading all pages, including apparent deletions.
		change, err := w.readBranch(ctx, repo, ref, rules)
		if err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, nil
}

func (w *Worker) readBranch(ctx context.Context, repo domain.RepositoryID, ref string, rules branchRules) (store.GitLabBranchChange, error) {
	sha, present, err := w.repository.LookupRef(ctx, repo, ref)
	if err != nil {
		return store.GitLabBranchChange{}, fmt.Errorf("look up GitLab branch %q: %w", ref, err)
	}
	if present && sha == "" {
		return store.GitLabBranchChange{}, errors.New("GitLab returned a branch without a SHA")
	}
	change := store.GitLabBranchChange{Ref: ref}
	if present {
		change.SHA, change.TicketKey = sha, rules.ticket(ref)
	}
	return change, nil
}
