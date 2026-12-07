package gitlabsync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"husky/internal/branchref"
	"husky/internal/domain"
	"husky/internal/metrics"
	"husky/internal/provider"
	"husky/internal/store"
)

const (
	pollInterval   = time.Second
	workTimeout    = 2 * time.Minute
	leaseTime      = workTimeout + 30*time.Second
	parallelBoards = 4
	scanBatchSize  = 64
)

type Worker struct {
	db         *store.Store
	repository provider.Repository
	wake       store.WakePipeline
	timeout    time.Duration
	scanLimit  int
}

func NewWorker(db *store.Store, repository provider.Repository, wake store.WakePipeline) *Worker {
	return &Worker{db: db, repository: repository, wake: wake, timeout: workTimeout, scanLimit: scanBatchSize}
}

func (w *Worker) Run(ctx context.Context) error {
	var workers sync.WaitGroup
	for range parallelBoards {
		workers.Go(func() { w.poll(ctx) })
	}
	workers.Wait()
	return nil
}

func (w *Worker) poll(ctx context.Context) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	beat := metrics.Loop(ctx, leaseTime+time.Minute)
	for ctx.Err() == nil {
		worked, err := w.runNext(ctx)
		beat(err)
		if err != nil && ctx.Err() == nil {
			slog.Error("GitLab synchronization failed", "error", err)
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce processes one due inbox event or one slice of a periodic scan.
func (w *Worker) RunOnce(ctx context.Context) error {
	_, err := w.runNext(ctx)
	return err
}

func (w *Worker) runNext(ctx context.Context) (bool, error) {
	work, err := w.db.ClaimNextGitLabSync(ctx, w.wake != nil, leaseTime)
	if err != nil || work == nil {
		return false, err
	}
	if err := w.runWork(ctx, *work); err != nil && !errors.Is(err, store.ErrGitLabSyncLeaseLost) {
		return true, fmt.Errorf("board %s: %w", work.Binding.Board.ID, err)
	}
	return true, nil
}

func (w *Worker) runWork(ctx context.Context, work store.GitLabSyncWork) error {
	lookupFailure, err := w.process(ctx, work)
	if err == nil {
		return lookupFailure
	}
	if ctx.Err() != nil || errors.Is(err, store.ErrGitLabSyncLeaseLost) {
		return err
	}
	return errors.Join(err, w.db.FailGitLabSync(ctx, work, err))
}

// process returns an individual lookup failure separately when its retry and
// the other verified changes have already been committed together.
func (w *Worker) process(ctx context.Context, work store.GitLabSyncWork) (lookupFailure, err error) {
	if work.Event.Kind == provider.EventCI {
		return nil, w.db.FinishGitLabSync(ctx, work, nil, w.wake)
	}
	remote, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	rules, err := w.branchRules(remote, work.Binding)
	if err != nil {
		return nil, err
	}
	if work.Event.Kind == provider.EventBranchPush {
		changes, err := w.pushChanges(remote, work, rules)
		if err != nil {
			return nil, err
		}
		return nil, w.db.FinishGitLabSync(ctx, work, changes, w.wake)
	}
	result, err := w.scanBranches(ctx, remote, &work, rules)
	if err != nil {
		return nil, err
	}
	return result.Failure, w.db.FinishGitLabScan(ctx, work, result)
}

type branchRules struct {
	base    string
	globs   []string
	key     *regexp.Regexp
	managed map[string]bool
}

func (r branchRules) eligible(ref string) bool {
	branch, ok := strings.CutPrefix(ref, branchref.Heads)
	return ok && branch != "" && branch != r.base && !branchref.IsManagedBranch(ref) && !r.managed[ref]
}

func (r branchRules) matches(ref string) bool {
	return branchref.MatchesTicketBranch(strings.TrimPrefix(ref, branchref.Heads), r.globs)
}

func (r branchRules) verifies(ref string, tracked bool) bool {
	return r.eligible(ref) && (tracked || r.matches(ref))
}

func (r branchRules) ticket(ref string) string {
	match := r.key.FindStringSubmatch(strings.TrimPrefix(ref, branchref.Heads))
	if len(match) > 1 {
		return match[1]
	}
	if len(match) == 1 {
		return match[0]
	}
	return ""
}

func (w *Worker) branchRules(ctx context.Context, binding store.Binding) (branchRules, error) {
	settings := binding.Settings
	patterns := settings.TicketBranchPatterns()
	if err := store.ValidateRepositoryBranches(settings.BaseBranch, patterns...); err != nil {
		return branchRules{}, err
	}
	key, err := regexp.Compile(settings.TicketKeyPattern)
	if err != nil {
		return branchRules{}, fmt.Errorf("invalid GitLab ticket key pattern: %w", err)
	}
	managed, err := w.db.DeploymentSuccessRefs(ctx, binding.Board.ID)
	return branchRules{base: settings.BaseBranch, globs: patterns, key: key, managed: managed}, err
}

func (w *Worker) pushChanges(ctx context.Context, work store.GitLabSyncWork, rules branchRules) ([]store.GitLabBranchChange, error) {
	ref := work.Event.Ref
	if !rules.eligible(ref) {
		return nil, nil
	}
	if !rules.matches(ref) {
		tracked, err := w.db.GitLabTracksBranch(ctx, work.Binding.Board.ID, ref)
		if err != nil || !tracked {
			return nil, err
		}
	}
	change, err := w.readBranch(ctx, work.Event.Repository, ref, rules)
	if err != nil {
		return nil, err
	}
	return []store.GitLabBranchChange{change}, nil
}

func (w *Worker) scanBranches(ctx, remote context.Context, work *store.GitLabSyncWork, rules branchRules) (store.GitLabScanVerification, error) {
	var result store.GitLabScanVerification
	repo := work.Binding.Board.Repository.RepositoryID
	remaining := w.scanLimit
	for !work.ScanListed && remaining > 0 && remote.Err() == nil {
		page, err := w.repository.ListBranches(remote, repo, work.ScanCursor)
		if err != nil {
			return result, fmt.Errorf("list GitLab branches: %w", err)
		}
		if err := w.db.SaveGitLabScanPage(ctx, work, page); err != nil {
			return result, err
		}
		remaining--
	}
	if !work.ScanListed || remaining == 0 || remote.Err() != nil {
		return result, nil
	}
	refs, err := w.db.GitLabScanRefs(ctx, *work, remaining)
	if err != nil {
		return result, err
	}
	for _, candidate := range refs {
		if remote.Err() != nil {
			break
		}
		ref := candidate.Ref
		if rules.verifies(ref, candidate.Tracked) {
			// A complete branch listing can still be stale, so verify each change against the ref.
			change, err := w.readBranch(remote, repo, ref, rules)
			if err != nil {
				result.FailedRef, result.Failure = ref, err
				break
			}
			result.Changes = append(result.Changes, change)
		}
		result.CheckedRefs = append(result.CheckedRefs, ref)
	}
	return result, nil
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
