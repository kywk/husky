package board

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

var (
	errMRSnapshotExpired = cardRouteError{http.StatusGone, "snapshot_expired"}
	errMRUnavailable     = cardRouteError{http.StatusBadGateway, "mr_unavailable"}
	errMRDenied          = cardRouteError{http.StatusForbidden, "mr_access_denied"}
)

type cardMergeRequestPage struct {
	BoardID    string                  `json:"boardId"`
	CardID     string                  `json:"cardId"`
	Provider   string                  `json:"provider"`
	State      string                  `json:"state"`
	FetchedAt  time.Time               `json:"fetchedAt"`
	Items      []provider.MergeRequest `json:"items"`
	NextCursor string                  `json:"nextCursor,omitempty"`
}

func (h *cardCollaboration) getCardMergeRequests(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	card, err := h.withCard(ctx, r)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			actor, _ := server.SubjectFromContext(ctx)
			h.snapshots.discardActorBoard(actor.ID, r.PathValue("id"))
		}
		respondCard(w, 0, nil, err)
		return
	}
	page, err := h.getCardPage(r, card, "incoming-merge-requests")
	if err != nil {
		respondCard(w, 0, nil, err)
		return
	}
	platform := h.platforms[card.Board.Repository.Provider]
	if platform == nil {
		respondCard(w, 0, nil, errMRUnavailable)
		return
	}
	snapshot, err := h.readMRSnapshot(ctx, card, page, platform)
	if errors.Is(err, provider.ErrMergeRequestAccessDenied) {
		err = errMRDenied
	}
	if err != nil {
		respondCard(w, 0, nil, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, snapshot.page(page))
}

func (h *cardCollaboration) readMRSnapshot(ctx context.Context, card cardScope, page cardPage, platform provider.IncomingMergeRequests) (mrSnapshot, error) {
	scope, boardIDs, err := h.cardMRScope(ctx, card)
	if err != nil {
		return mrSnapshot{}, err
	}
	previous, generation := h.snapshots.find(scope, page.after.Snapshot)
	continuing := page.after.Snapshot != ""
	if continuing && !previous.containsCursor(page.after) {
		return mrSnapshot{}, errMRSnapshotExpired
	}
	if continuing {
		if err := h.checkMRSnapshotSources(ctx, previous, boardIDs); err != nil {
			return mrSnapshot{}, err
		}
	}

	var items []provider.MergeRequest
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	if continuing {
		sources := mergeRequestSources(previous.page(page).Items)
		err = platform.CheckIncomingMergeRequestAccess(call, card.Board.Repository, card.Ref, sources)
	} else {
		items, err = platform.ListIncomingMergeRequests(call, card.Board.Repository, card.Ref)
	}
	cancel()
	if errors.Is(err, provider.ErrMergeRequestAccessDenied) {
		h.snapshots.deny(scope.connectionID)
		return mrSnapshot{}, err
	}
	if ctx.Err() != nil {
		return mrSnapshot{}, ctx.Err()
	}
	// Settings and Husky visibility may have changed while GitLab was responding.
	current, boardIDs, scopeErr := h.cardMRScope(ctx, card)
	if scopeErr != nil {
		return mrSnapshot{}, scopeErr
	}
	if current != scope {
		h.snapshots.discard(previous)
		if continuing {
			return mrSnapshot{}, errMRSnapshotExpired
		}
		return mrSnapshot{}, errMRUnavailable
	}
	if !continuing && err == nil {
		visible, err := h.filterMRSourceBoards(ctx, scope, boardIDs, items)
		if err != nil {
			return mrSnapshot{}, err
		}
		return h.snapshots.save(scope, generation, sortMergeRequests(visible))
	}
	if previous.id == "" {
		return mrSnapshot{}, errMRUnavailable
	}
	if err := h.checkMRSnapshotSources(ctx, previous, boardIDs); err != nil {
		if !continuing && errors.Is(err, errMRSnapshotExpired) {
			return mrSnapshot{}, errMRUnavailable
		}
		return mrSnapshot{}, err
	}
	snapshot, snapshotErr := h.snapshots.confirm(previous, generation, err != nil)
	if !continuing && errors.Is(snapshotErr, errMRSnapshotExpired) {
		return mrSnapshot{}, errMRUnavailable
	}
	return snapshot, snapshotErr
}

func (h *cardCollaboration) cardMRScope(ctx context.Context, card cardScope) (mrScope, []string, error) {
	scope := mrScope{boardID: card.Board.ID, cardID: card.CardID, workspaceID: card.Board.WorkspaceID,
		actorID: card.Actor.ID, repository: card.Board.Repository.RepositoryID, ref: card.Ref}
	err := h.db.Pool().QueryRow(ctx, `
		SELECT r.connection_id::text, COALESCE(g.revision, 0), r.instance_id::text, r.project_id
		FROM boards b JOIN repositories r ON r.id = b.repository_id
		LEFT JOIN workspace_gitlab_settings g ON g.workspace_id = b.workspace_id
		WHERE b.id = $1
	`, card.Board.ID).Scan(&scope.connectionID, &scope.revision, &scope.repository.Instance, &scope.repository.ProjectID)
	if err != nil {
		return mrScope{}, nil, err
	}
	if scope.repository != card.Board.Repository.RepositoryID {
		return mrScope{}, nil, store.ErrNotFound
	}
	boards, err := h.server.VisibleBoards(ctx, scope.workspaceID)
	if err != nil {
		return mrScope{}, nil, err
	}
	visible := make([]string, 0, len(boards))
	for _, board := range boards {
		visible = append(visible, board.ID)
	}
	slices.Sort(visible)
	if _, ok := slices.BinarySearch(visible, card.Board.ID); !ok {
		return mrScope{}, nil, store.ErrNotFound
	}
	scope.visibility = strings.Join(visible, ",")
	return scope, visible, nil
}

func (h *cardCollaboration) filterMRSourceBoards(ctx context.Context, scope mrScope, visibleBoards []string, items []provider.MergeRequest) ([]provider.MergeRequest, error) {
	sources := mergeRequestSources(items)
	var sourceIDs []string
	for _, source := range sources {
		if source != scope.repository && source.Instance == scope.repository.Instance && source.Provider == scope.repository.Provider {
			sourceIDs = append(sourceIDs, source.ProjectID)
		}
	}
	registered := map[string]string{}
	if len(sourceIDs) != 0 {
		var err error
		registered, err = h.db.RegisteredGitLabProjectBoards(ctx, scope.workspaceID, scope.repository.Instance, sourceIDs)
		if err != nil {
			return nil, err
		}
	}
	visible := make([]provider.MergeRequest, 0, len(items))
	for _, item := range items {
		source := item.Source.Repository.RepositoryID
		if item.Target.Repository.RepositoryID != scope.repository || item.Target.BranchRef != scope.ref ||
			source.Provider != scope.repository.Provider || source.Instance != scope.repository.Instance || source.ProjectID == "" {
			continue
		}
		if boardID, managed := registered[source.ProjectID]; managed {
			if _, ok := slices.BinarySearch(visibleBoards, boardID); !ok {
				continue
			}
		}
		visible = append(visible, item)
	}
	return visible, nil
}

func (h *cardCollaboration) checkMRSnapshotSources(ctx context.Context, snapshot mrSnapshot, boardIDs []string) error {
	visible, err := h.filterMRSourceBoards(ctx, snapshot.scope, boardIDs, snapshot.items)
	if err == nil && len(visible) != len(snapshot.items) {
		h.snapshots.discard(snapshot)
		return errMRSnapshotExpired
	}
	return err
}

func mergeRequestSources(items []provider.MergeRequest) []domain.RepositoryID {
	seen := make(map[domain.RepositoryID]bool)
	var sources []domain.RepositoryID
	for _, item := range items {
		id := item.Source.Repository.RepositoryID
		if !seen[id] {
			sources = append(sources, id)
			seen[id] = true
		}
	}
	return sources
}

func sortMergeRequests(items []provider.MergeRequest) []provider.MergeRequest {
	slices.SortStableFunc(items, func(a, b provider.MergeRequest) int {
		if order := b.UpdatedAt.Compare(a.UpdatedAt); order != 0 {
			return order
		}
		x, xErr := strconv.ParseUint(a.ID, 10, 64)
		y, yErr := strconv.ParseUint(b.ID, 10, 64)
		switch {
		case xErr == nil && yErr == nil && x != y:
			return cmp.Compare(y, x)
		case (xErr == nil) != (yErr == nil):
			if xErr == nil {
				return -1
			}
			return 1
		default:
			return cmp.Compare(b.ID, a.ID)
		}
	})
	seen := make(map[string]bool, len(items))
	return slices.DeleteFunc(items, func(item provider.MergeRequest) bool {
		duplicate := seen[item.ID]
		seen[item.ID] = true
		return duplicate
	})
}

func (s mrSnapshot) containsCursor(after cardCursor) bool {
	if s.id == "" || after.Ordinal < 1 || after.Ordinal >= len(s.items) {
		return false
	}
	last := s.items[after.Ordinal-1]
	return last.ID == after.ID && last.UpdatedAt.Equal(after.At)
}

func (s mrSnapshot) page(page cardPage) cardMergeRequestPage {
	start := page.after.Ordinal
	end := min(len(s.items), start+page.limit)
	result := cardMergeRequestPage{
		BoardID: s.scope.boardID, CardID: s.scope.cardID, Provider: s.scope.repository.Provider,
		State: "ready", FetchedAt: s.fetchedAt, Items: s.items[start:end],
	}
	if s.stale {
		result.State = "stale"
	}
	if end < len(s.items) {
		last := s.items[end-1]
		result.NextCursor = page.cursor(cardCursor{At: last.UpdatedAt, ID: last.ID, Ordinal: end, Snapshot: s.id})
	}
	return result
}
