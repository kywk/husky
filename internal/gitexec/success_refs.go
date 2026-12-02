package gitexec

import (
	"context"
	"fmt"
	"strings"

	"husky/internal/branchref"
	"husky/internal/provider"
)

func (repo Repository) checkSuccessUpdate(ctx context.Context, update provider.RefUpdate) error {
	name, isHead := strings.CutPrefix(update.Ref, branchref.Heads)
	if !isHead || update.NewSHA == "" || update.RequireFastForward || repo.AuthorizeSuccessRef == nil {
		return fmt.Errorf("Git success ref update is not allowed for %q", update.Ref)
	}
	target, targetRef := strings.CutPrefix(name, "husky/targets/")
	isTargetRef := targetRef && target != "" && !strings.Contains(target, "/")
	if !isFixedRef(update.Ref) && !isTargetRef {
		base := strings.TrimPrefix(repo.BaseRef, branchref.Heads)
		if err := branchref.ValidateSuccessBranch(name, base, repo.TicketBranchPatterns...); err != nil {
			return err
		}
	}
	return repo.AuthorizeSuccessRef(ctx, update)
}
