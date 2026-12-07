package gitexec

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"husky/internal/domain"
	"husky/internal/provider"
)

// Repository is the Git endpoint and configured base branch for a repository ID.
type Repository struct {
	// Remote is a Git URL, SSH address, or absolute local repository path.
	Remote string
	// BaseRef defaults to refs/heads/main.
	BaseRef string
	// TicketBranchPatterns match short names of source branches.
	TicketBranchPatterns []string
	// AuthorizeSuccessRef verifies the pinned ref and deployment evidence for a run.
	AuthorizeSuccessRef func(context.Context, provider.RefUpdate) error
	// HTTPToken authenticates Git requests to Remote. HTTPUsername defaults to oauth2.
	HTTPToken    string
	HTTPUsername string
	// SkipTLSVerify applies to Git HTTPS requests for Remote.
	SkipTLSVerify bool
}

// Executor builds and publishes Git candidates in per-operation checkouts.
type Executor struct {
	resolve func(context.Context, domain.RepositoryID) (Repository, error)
	cache   *Cache
}

var _ provider.GitExecutor = (*Executor)(nil)

// New uses resolve to look up the Git endpoint for each repository operation.
func New(resolve func(context.Context, domain.RepositoryID) (Repository, error)) *Executor {
	return &Executor{resolve: resolve}
}

// UseCache lets later operations borrow objects from cache. Call it before use.
func (e *Executor) UseCache(cache *Cache) {
	e.cache = cache
}

// run performs op in a fresh checkout. When a cached attempt fails, op runs again
// fully isolated, so the cache never decides an outcome that is an error.
func (e *Executor) run(ctx context.Context, id domain.RepositoryID, repo Repository, shaLength int, op func(checkout) error) error {
	attempt := func(use *cacheUse) error {
		work, err := newCheckout(ctx, repo, shaLength)
		if err != nil {
			return err
		}
		work.cache = use
		defer work.close()
		return op(work)
	}
	if e.cache == nil {
		return attempt(nil)
	}
	use := e.cache.use(id, shaLength)
	err := attempt(use)
	if err == nil || !use.tried || use.final || ctx.Err() != nil || errors.Is(err, provider.ErrRefChanged) {
		return err
	}
	retryErr := attempt(nil)
	if retryErr == nil && !errors.Is(err, errUnadvertised) {
		use.discard()
	}
	return retryErr
}

// Build reports the outcome of each attempted step. The caller keeps the
// unattempted steps pending and persists the reported outcomes.
func (e *Executor) Build(
	ctx context.Context,
	repoID domain.RepositoryID,
	previewRef string,
	snapshot domain.RunSnapshot,
	recordStep func(domain.MergeStep) error,
) (string, error) {
	if !isPreviewRef(previewRef) {
		return "", fmt.Errorf("invalid preview ref %q", previewRef)
	}
	if recordStep == nil {
		return "", errors.New("merge step recorder is required")
	}
	base := strings.ToLower(snapshot.BaseSHA)
	if !validSHA(base, len(base)) {
		return "", fmt.Errorf("invalid base commit SHA %q", base)
	}
	repo, err := e.repository(ctx, repoID)
	if err != nil {
		return "", err
	}
	// A retried attempt repeats the same deterministic steps; report each once.
	// A cached attempt's failed step waits until it is known not to be retried.
	var candidate string
	var failed *domain.MergeStep
	recorded := 0
	err = e.run(ctx, repoID, repo, len(base), func(work checkout) (err error) {
		failed = nil
		seen := 0
		candidate, err = work.build(ctx, previewRef, snapshot, base, func(step domain.MergeStep) error {
			if step.Status == domain.StepFailed && work.cache != nil {
				failed = &step
				return nil
			}
			if seen++; seen <= recorded {
				return nil
			}
			if err := recordStep(step); err != nil {
				if work.cache != nil {
					work.cache.final = true
				}
				return err
			}
			recorded = seen
			return nil
		})
		return err
	})
	if err != nil {
		if failed != nil {
			if recordErr := recordStep(*failed); recordErr != nil {
				err = errors.Join(err, fmt.Errorf("record %s merge step for %s: %w", failed.Kind, failed.InputSHA, recordErr))
			}
		}
		return "", err
	}
	return candidate, nil
}

func (work checkout) build(ctx context.Context, previewRef string, snapshot domain.RunSnapshot, base string, recordStep func(domain.MergeStep) error) (string, error) {
	if err := work.checkRef(ctx, previewRef); err != nil {
		return "", err
	}
	if err := work.fetchHeads(ctx); err != nil {
		return "", err
	}
	published, err := work.inputSHA(ctx, previewRef)
	if err != nil {
		return "", err
	}
	if err := work.ensureCommit(ctx, base); err != nil {
		return "", err
	}
	branch := strings.TrimPrefix(previewRef, headsPrefix)
	if _, err := work.git(ctx, "checkout", "--quiet", "--no-track", "-b", branch, base); err != nil {
		return "", err
	}

	if published != "" {
		return work.replay(ctx, previewRef, published, snapshot, base, recordStep)
	}
	candidate, err := work.assemble(ctx, snapshot, base, true, recordStep)
	if err != nil || candidate == "" {
		return "", err
	}
	if err := work.push(ctx, previewRef, "", candidate); err != nil {
		if !errors.Is(err, provider.ErrRefChanged) {
			return "", err
		}
		if err := work.expectRef(ctx, previewRef, candidate); err != nil {
			return "", err
		}
	}
	return candidate, nil
}

func (w checkout) replay(ctx context.Context, ref, published string, snapshot domain.RunSnapshot, base string, record func(domain.MergeStep) error) (string, error) {
	var steps []domain.MergeStep
	// The preview retains the original commits even if a source branch later disappears.
	candidate, err := w.assemble(ctx, snapshot, base, false, func(step domain.MergeStep) error {
		steps = append(steps, step)
		return nil
	})
	if err != nil {
		return "", err
	}
	if candidate != published {
		return "", refChanged(ref)
	}
	if err := w.expectRef(ctx, ref, candidate); err != nil {
		return "", err
	}
	for _, step := range steps {
		if err := record(step); err != nil {
			return "", fmt.Errorf("replay %s merge step for %s: %w", step.Kind, step.InputSHA, err)
		}
	}
	return candidate, nil
}

func (w checkout) assemble(ctx context.Context, snapshot domain.RunSnapshot, base string, checkBranches bool, record func(domain.MergeStep) error) (string, error) {
	candidate := base
	var err error
	if snapshot.Upstream != nil {
		step := domain.MergeStep{Kind: domain.StepUpstream, InputSHA: snapshot.Upstream.SHA}
		candidate, err = w.recordMerge(ctx, step, nil, checkBranches, record)
		if err != nil || candidate == "" {
			return "", err
		}
	}
	for _, card := range snapshot.Cards {
		step := domain.MergeStep{Kind: domain.StepCard, CardID: card.CardID, InputSHA: card.SHA}
		candidate, err = w.recordMerge(ctx, step, &card, checkBranches, record)
		if err != nil || candidate == "" {
			return "", err
		}
	}
	return candidate, nil
}

func (w checkout) recordMerge(ctx context.Context, step domain.MergeStep, card *domain.CardSnapshot, checkBranches bool, record func(domain.MergeStep) error) (string, error) {
	err := w.merge(ctx, &step, card, checkBranches)
	if err != nil {
		step.Status = domain.StepFailed
	}
	if recordErr := record(step); recordErr != nil {
		return "", errors.Join(err, fmt.Errorf("record %s merge step for %s: %w", step.Kind, step.InputSHA, recordErr))
	}
	return step.ResultSHA, err
}

func (w checkout) merge(ctx context.Context, step *domain.MergeStep, card *domain.CardSnapshot, checkBranches bool) error {
	if card != nil {
		if !card.BranchPresent {
			step.Status = domain.StepMissingBranch
			return nil
		}
		if checkBranches {
			present, err := w.hasBranch(ctx, card.BranchRef)
			if err != nil {
				return err
			}
			if !present {
				step.Status = domain.StepMissingBranch
				return nil
			}
		}
	}
	sha := strings.ToLower(step.InputSHA)
	if !validSHA(sha, w.shaLength) {
		return fmt.Errorf("invalid %s commit SHA %q", step.Kind, step.InputSHA)
	}
	if err := w.ensureCommit(ctx, sha); err != nil {
		return err
	}
	date, err := w.mergeDate(ctx, sha)
	if err != nil {
		return err
	}
	w.env = append(w.env, "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	message := "Husky: merge " + string(step.Kind) + " " + sha
	if _, err := w.git(ctx, "merge", "--no-ff", "--no-edit", "-m", message, "--", sha); err != nil {
		paths, diffErr := w.git(ctx, "diff", "--name-only", "--diff-filter=U", "-z", "--")
		if diffErr != nil || paths == "" {
			return errors.Join(err, diffErr)
		}
		step.Status = domain.StepConflict
		step.ConflictFiles = strings.Split(strings.TrimSuffix(paths, "\x00"), "\x00")
		return nil
	}
	head, err := w.git(ctx, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	step.Status = domain.StepMerged
	step.ResultSHA = strings.TrimSpace(head)
	return nil
}

func (w checkout) mergeDate(ctx context.Context, sha string) (string, error) {
	// Stable parent dates make the same snapshot produce the same merge commits.
	output, err := w.git(ctx, "show", "--no-patch", "--format=%ct", "HEAD", sha)
	if err != nil {
		return "", err
	}
	var latest uint64
	for _, date := range strings.Fields(output) {
		value, err := strconv.ParseUint(date, 10, 64)
		if err != nil {
			return "", fmt.Errorf("read merge parent timestamp: %w", err)
		}
		latest = max(latest, value)
	}
	return fmt.Sprintf("@%d +0000", latest), nil
}

func (e *Executor) repository(ctx context.Context, id domain.RepositoryID) (Repository, error) {
	if e.resolve == nil {
		return Repository{}, errors.New("repository resolver is required")
	}
	repo, err := e.resolve(ctx, id)
	if err != nil {
		return Repository{}, fmt.Errorf("resolve Git repository: %w", err)
	}
	if repo.BaseRef == "" {
		repo.BaseRef = headsPrefix + "main"
	}
	if !isBaseRef(repo.BaseRef) {
		return Repository{}, fmt.Errorf("invalid base branch ref %q", repo.BaseRef)
	}
	return repo, nil
}
