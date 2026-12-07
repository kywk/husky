package gitexec

import (
	"context"
	"fmt"
	"strings"

	"husky/internal/branchref"
	"husky/internal/domain"
	"husky/internal/provider"
)

const headsPrefix = branchref.Heads

func isPreviewRef(ref string) bool {
	name, ok := strings.CutPrefix(ref, headsPrefix+"preview/")
	if !ok {
		return false
	}
	target, runID, ok := strings.Cut(name, "/")
	if target == "release" {
		key, id, ok := strings.Cut(runID, "/")
		return ok && key != "" && id != "" && !strings.Contains(id, "/")
	}
	if target == "lines" {
		return ok && runID != "" && !strings.Contains(runID, "/")
	}
	// Upgraded runs may still be building or cleaning up a recorded QAS preview.
	return ok && (target == "dev" || target == "sit" || target == "qas") && runID != "" && !strings.Contains(runID, "/")
}

func isFixedRef(ref string) bool {
	name, ok := strings.CutPrefix(ref, headsPrefix+"husky/")
	if !ok {
		return false
	}
	if name == "dev" || name == "sit" || name == "qas" {
		return true
	}
	key, ok := strings.CutPrefix(name, "release/")
	return ok && key != "" && !strings.Contains(key, "/")
}

func isProductionPreviewRef(ref string) bool {
	id, ok := strings.CutPrefix(ref, headsPrefix+"preview/production/")
	return ok && id != "" && !strings.Contains(id, "/")
}

func (e *Executor) CompareAndSwapRef(ctx context.Context, id domain.RepositoryID, update provider.RefUpdate) error {
	repo, err := e.repository(ctx, id)
	if err != nil {
		return err
	}
	ref := update.Ref
	oldSHA, newSHA := strings.ToLower(update.ExpectedSHA), strings.ToLower(update.NewSHA)
	switch {
	case update.SuccessRunID != "":
		if err := repo.checkSuccessUpdate(ctx, update); err != nil {
			return err
		}
	case isPreviewRef(ref) || isProductionPreviewRef(ref):
		if (oldSHA == "") == (newSHA == "") {
			return fmt.Errorf("preview ref %q requires either creation or cleanup", ref)
		}
	case isFixedRef(ref) && newSHA != "":
	case ref == repo.BaseRef && update.RequireFastForward && oldSHA != "" && newSHA != "":
	default:
		return fmt.Errorf("Git ref update is not allowed for %q", ref)
	}
	length := max(len(oldSHA), len(newSHA))
	if (oldSHA != "" && !validSHA(oldSHA, length)) || (newSHA != "" && !validSHA(newSHA, length)) {
		return fmt.Errorf("invalid commit SHA for %s", ref)
	}
	return e.run(ctx, id, repo, length, func(work checkout) error {
		return work.compareAndSwap(ctx, update, oldSHA, newSHA)
	})
}

func (work checkout) compareAndSwap(ctx context.Context, update provider.RefUpdate, oldSHA, newSHA string) error {
	ref := update.Ref
	if err := work.checkRef(ctx, ref); err != nil {
		return err
	}
	if err := work.expectRef(ctx, ref, oldSHA); err != nil {
		return err
	}
	if oldSHA == newSHA {
		return nil
	}
	if update.RequireFastForward && oldSHA != "" && newSHA != "" {
		fastForward, err := work.isAncestor(ctx, oldSHA, newSHA)
		if err != nil {
			return err
		}
		if !fastForward {
			return fmt.Errorf("cannot fast-forward %s from %s to %s", ref, oldSHA, newSHA)
		}
	} else if newSHA != "" {
		if err := work.ensureCommit(ctx, newSHA); err != nil {
			return err
		}
	}
	return work.push(ctx, ref, oldSHA, newSHA)
}

// IsAncestor checks whether descendant contains ancestor, including equality.
// Both SHAs must name commits in the configured repository.
func (e *Executor) IsAncestor(ctx context.Context, id domain.RepositoryID, ancestor, descendant string) (bool, error) {
	if !validSHA(ancestor, len(descendant)) || !validSHA(descendant, len(descendant)) {
		return false, fmt.Errorf("invalid ancestry check SHAs %q and %q", ancestor, descendant)
	}
	repo, err := e.repository(ctx, id)
	if err != nil {
		return false, err
	}
	var contains bool
	err = e.run(ctx, id, repo, len(descendant), func(work checkout) (err error) {
		contains, err = work.isAncestor(ctx, strings.ToLower(ancestor), strings.ToLower(descendant))
		return err
	})
	return contains, err
}

func (w checkout) isAncestor(ctx context.Context, ancestor, descendant string) (bool, error) {
	if err := w.ensureCommit(ctx, descendant); err != nil {
		return false, err
	}
	if err := w.ensureCommit(ctx, ancestor); err != nil {
		return false, err
	}
	_, err := w.git(ctx, "merge-base", "--is-ancestor", ancestor, descendant)
	if exitCode(err, 1) {
		return false, nil
	}
	return err == nil, err
}

func isBaseRef(ref string) bool {
	name, ok := strings.CutPrefix(ref, headsPrefix)
	return ok && branchref.ValidateBaseBranch(name) == nil
}

func (w checkout) checkRef(ctx context.Context, ref string) error {
	if _, err := w.git(ctx, "check-ref-format", ref); err != nil {
		return fmt.Errorf("invalid ref %q: %w", ref, err)
	}
	return nil
}

func (w checkout) lookupRef(ctx context.Context, ref string) (string, error) {
	output, err := w.remoteGit(ctx, "ls-remote", "--refs", "--", w.remote, ref)
	return refSHA(output, ref), err
}

func refSHA(output, ref string) string {
	for _, line := range strings.Split(output, "\n") {
		sha, name, ok := strings.Cut(line, "\t")
		if ok && name == ref {
			return sha
		}
	}
	return ""
}

func (w checkout) expectRef(ctx context.Context, ref, sha string) error {
	current, err := w.lookupRef(ctx, ref)
	if err != nil {
		return err
	}
	if current != sha {
		return refChanged(ref)
	}
	return nil
}

func (w checkout) push(ctx context.Context, ref, oldSHA, newSHA string) error {
	lease := "--force-with-lease=" + ref + ":" + oldSHA
	output, err := w.remoteGit(ctx, "push", "--porcelain", "--no-follow-tags", "--no-recurse-submodules",
		lease, "--", w.remote, newSHA+":"+ref)
	for _, line := range strings.Split(output, "\n") {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 || !strings.HasSuffix(fields[1], ":"+ref) {
			continue
		}
		switch fields[0] {
		case "=":
			// Git skips the lease check when the new SHA already matches the ref.
			if oldSHA != newSHA {
				return refChanged(ref)
			}
		case "!":
			if fields[2] == "[rejected] (stale info)" {
				return refChanged(ref)
			}
			// The advertised ref can change again while receive-pack is running.
			if current, lookupErr := w.lookupRef(ctx, ref); lookupErr == nil && current != oldSHA {
				return refChanged(ref)
			}
		}
	}
	// Retrying a push whose effect is unknown would report a different outcome.
	if err != nil && w.cache != nil {
		if current, lookupErr := w.lookupRef(ctx, ref); lookupErr != nil || current != oldSHA {
			w.cache.final = true
		}
	}
	return err
}

func refChanged(ref string) error {
	return fmt.Errorf("%s: %w", ref, provider.ErrRefChanged)
}
