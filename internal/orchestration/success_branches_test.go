package orchestration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/gitexec"
	"husky/internal/provider"
	"husky/internal/store"
)

func TestPostgresPinnedSuccessBranchesUseRealGit(t *testing.T) {
	f, ci, _ := deploymentFixture(t)
	configureTestLines(f)
	const legacyRef = "refs/heads/deploy/uat"
	const nextRef = "refs/heads/deploy/uat-next"
	const qaRef = "refs/heads/deploy/qa"
	const eastRef = "refs/heads/deploy/east"
	check(t, changeSuccessBranches(f, map[string]string{"uat": "deploy/uat", "qa": "deploy/qa", "east": "deploy/east"}))

	root := t.TempDir()
	bare, source := filepath.Join(root, "remote.git"), filepath.Join(root, "source")
	gitOutput(t, root, "init", "--bare", "--initial-branch=main", bare)
	gitOutput(t, root, "init", "--initial-branch=main", source)
	gitOutput(t, source, "commit", "--allow-empty", "-m", "base")
	base := gitOutput(t, source, "rev-parse", "HEAD")
	gitOutput(t, source, "switch", "-c", "ticket/PAY-1")
	gitOutput(t, source, "commit", "--allow-empty", "-m", "ticket")
	ticket := gitOutput(t, source, "rev-parse", "HEAD")
	gitOutput(t, source, "push", bare, "--all")
	gitOutput(t, bare, "update-ref", legacyRef, base)

	repo := localRefRepository{bare: bare}
	git := gitexec.New(func(context.Context, domain.RepositoryID) (gitexec.Repository, error) {
		return gitexec.Repository{
			Remote: bare, TicketBranchPatterns: []string{"ticket/*"},
			AuthorizeSuccessRef: func(ctx context.Context, update provider.RefUpdate) error {
				return f.db.AuthorizeSuccessRef(ctx, f.board.ID, update)
			},
		}, nil
	})
	assertRef := func(ref, wantSHA string) {
		t.Helper()
		got, found, err := repo.LookupRef(f.ctx, f.board.Repository.RepositoryID, ref)
		if err != nil || got != wantSHA || found != (wantSHA != "") {
			t.Fatalf("%s = %q, want %q (found=%t, err=%v)", ref, got, wantSHA, found, err)
		}
	}
	f.work = f.withProviders(repo, git, ci)
	batch := f.release("A", 3)
	f.card(batch, "PAY-1", ticket, 0)
	f.queue(batch, true)
	f.now = f.now.Add(10 * time.Second)
	legacy := f.buildNext(batch)
	if legacy.SuccessRef != legacyRef || !legacyPath(t, f, legacy.ID) {
		t.Fatalf("legacy schedule did not pin the configured ref: %+v", legacy)
	}
	f.phase(1)
	assertRef(legacyRef, base)
	f.now = f.now.Add(5 * time.Second)
	f.success(ci, legacy)
	f.phase(1)
	hook := filepath.Join(bare, "hooks", "update")
	check(t, os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0700))
	f.phase(1)
	if loaded := f.run(legacy.ID); loaded.Status != domain.RunRefSyncPending || ci.starts != 1 {
		t.Fatalf("successful deployment did not survive a rejected Git update: %+v", loaded)
	}
	assertRef(legacyRef, base)
	check(t, changeSuccessBranches(f, map[string]string{"uat": "deploy/uat-next"}))
	if err := changeSuccessBranches(f, map[string]string{"east": "deploy/uat/child"}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("accepted a branch colliding with an in-flight run: %v", err)
	}
	baseCollision := "deploy/uat-next"
	_, err := f.db.UpdateBoardSettings(f.ctx, f.board.ID, store.SettingsPatch{BaseBranch: &baseCollision})
	if !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("repo settings accepted the configured success branch as base: %v", err)
	}
	check(t, os.Remove(hook))
	gitOutput(t, bare, "update-ref", legacyRef, ticket, base)
	f.now = f.now.Add(5 * time.Second)
	f.work = f.withProviders(repo, git, ci)
	f.phase(1)
	assertRef(legacyRef, ticket)
	if f.run(legacy.ID).Status != domain.RunRefSyncPending {
		t.Fatal("stale ref unexpectedly synchronized")
	}
	gitOutput(t, bare, "update-ref", legacyRef, base, ticket)
	check(t, f.store.RetryRun(f.ctx, f.board.ID, legacy.ID, f.now))
	f.phase(2)
	assertRef(legacyRef, legacy.CandidateSHA)
	assertRef(nextRef, "")
	assertRef(legacy.PreviewRef, "")
	if completed := f.run(legacy.ID); completed.Status != domain.RunSucceeded || completed.SuccessRef != legacyRef || ci.starts != 1 {
		t.Fatalf("retry did not finish the original ref and deployment: %+v", completed)
	}

	card := f.card(f.list(domain.ListLocal), "PAY-2", ticket, 0)
	gitOutput(t, bare, "update-ref", "refs/heads/ticket/PAY-2", ticket)
	queueTestLine(f, "internal", card)
	f.now = f.now.Add(10 * time.Second)
	check(t, f.work.ScheduleLine(f.ctx))
	f.phase(3)
	runtime, err := f.store.TargetRuntime(f.ctx, f.board.ID, "qa")
	check(t, err)
	if runtime.Active == nil {
		t.Fatal("configured target has no active run")
	}
	configured := f.run(runtime.Active.RunID)
	if configured.SuccessRef != qaRef || legacyPath(t, f, configured.ID) {
		t.Fatalf("configured schedule did not pin the configured ref: %+v", configured)
	}
	assertRef(qaRef, "")
	f.now = f.now.Add(5 * time.Second)
	evidence := f.success(ci, configured)
	f.phase(2)
	assertRef(qaRef, configured.CandidateSHA)
	var revision domain.Revision
	check(t, f.db.Pool().QueryRow(f.ctx, `SELECT lines_revision FROM boards WHERE id = $1`, f.board.ID).Scan(&revision))
	runs, err := f.store.fanout(f.ctx, f.board.ID, configured.ID, fanoutRequest{ExpectedRevision: revision, TargetIDs: []string{"east"}}, f.now)
	check(t, err)
	promotion := runs[0]
	if promotion.SuccessRef != eastRef || promotion.CandidateSHA != configured.CandidateSHA || promotion.ArtifactID != evidence.ArtifactID {
		t.Fatalf("fan-out did not use the destination ref and original candidate: %+v", promotion)
	}
	check(t, f.work.ScheduleLine(f.ctx))
	f.phase(2)
	f.now = f.now.Add(5 * time.Second)
	recordLineEvidence(f, ci, promotion.ID, evidence.ArtifactID)
	f.phase(1)
	check(t, os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0700))
	f.phase(1)
	assertRef(eastRef, "")
	if f.run(promotion.ID).Status != domain.RunRefSyncPending {
		t.Fatal("fan-out did not retain its successful deployment for ref retry")
	}
	check(t, os.Remove(hook))
	check(t, f.store.RetryRun(f.ctx, f.board.ID, promotion.ID, f.now))
	f.phase(1)
	assertRef(eastRef, configured.CandidateSHA)
	assertRef("refs/heads/main", base)
	assertRef("refs/heads/ticket/PAY-1", ticket)
	if f.run(promotion.ID).Status != domain.RunSucceeded || ci.starts != 3 {
		t.Fatal("fan-out did not finish with one dispatch per target")
	}

	// A delayed success push stays excluded after settings no longer name that ref.
	pattern := "deploy/uat"
	_, err = f.db.UpdateBoardSettings(f.ctx, f.board.ID, store.SettingsPatch{TicketBranchPattern: &pattern})
	check(t, err)
	binding, err := f.db.BindingByBoard(f.ctx, f.board.ID)
	check(t, err)
	for _, ref := range []string{legacyRef, nextRef} {
		check(t, f.db.EnqueueGitLabEvent(f.ctx, binding.Connection.ID, provider.Event{
			Kind: provider.EventBranchPush, ID: ref, Ref: ref, Repository: f.board.Repository.RepositoryID,
		}))
	}
	var events int
	check(t, f.db.Pool().QueryRow(f.ctx, `SELECT count(*) FROM gitlab_event_inbox`).Scan(&events))
	if events != 0 {
		t.Fatalf("success branches reached the branch webhook inbox: %d", events)
	}
}

func legacyPath(t *testing.T, f *fixture, runID string) bool {
	t.Helper()
	var legacy bool
	check(t, f.db.Pool().QueryRow(f.ctx, `SELECT line_id IS NULL FROM orchestration_runs WHERE id = $1`, runID).Scan(&legacy))
	return legacy
}

func changeSuccessBranches(f *fixture, names map[string]string) error {
	return pgx.BeginFunc(f.ctx, f.db.Pool(), func(tx pgx.Tx) error {
		if err := lockBoard(f.ctx, tx, f.board.ID); err != nil {
			return err
		}
		var targets []store.TargetSuccessBranch
		if err := tx.QueryRow(f.ctx, `INSERT INTO deployment_line_configs (board_id, revision, topology)
			SELECT b.id, c.revision + 1, jsonb_set(c.topology, '{targets}', (
				SELECT jsonb_agg(CASE WHEN $2::jsonb ? (target->>'id')
				    THEN target || jsonb_build_object('successBranch', $2::jsonb->>(target->>'id')) ELSE target END ORDER BY n)
				FROM jsonb_array_elements(c.topology->'targets') WITH ORDINALITY AS targets(target, n)))
			FROM boards b JOIN deployment_line_configs c ON (c.board_id, c.revision) = (b.id, b.lines_config_revision)
			WHERE b.id = $1 RETURNING topology->'targets'`, f.board.ID, names).Scan(&targets); err != nil {
			return err
		}
		if err := store.ValidateBoardSuccessBranches(f.ctx, tx, f.board.ID, targets); err != nil {
			return err
		}
		_, err := tx.Exec(f.ctx, `UPDATE boards SET lines_config_revision = lines_config_revision + 1,
			lines_revision = lines_revision + 1 WHERE id = $1`, f.board.ID)
		return err
	})
}
