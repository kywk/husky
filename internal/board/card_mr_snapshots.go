package board

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
)

const mrSnapshotTTL = 15 * time.Minute

type mrScope struct {
	boardID, cardID, workspaceID, actorID string
	repository                            domain.RepositoryID
	ref, connectionID, visibility         string
	revision                              domain.Revision
}

type mrSnapshot struct {
	id        string
	scope     mrScope
	fetchedAt time.Time
	items     []provider.MergeRequest
	stale     bool
}

type mrSnapshots struct {
	mu          sync.Mutex
	items       map[string]mrSnapshot
	revocations map[string]uint64
	now         func() time.Time
}

func newMRSnapshots() mrSnapshots {
	return mrSnapshots{items: make(map[string]mrSnapshot), revocations: make(map[string]uint64), now: time.Now}
}

func (s *mrSnapshots) prune(scope mrScope) {
	now := s.now()
	for id, snapshot := range s.items {
		previous := snapshot.scope
		settingsChanged := previous.boardID == scope.boardID && (previous.connectionID != scope.connectionID ||
			previous.revision != scope.revision || previous.repository != scope.repository)
		visibilityChanged := previous.workspaceID == scope.workspaceID && previous.actorID == scope.actorID && previous.visibility != scope.visibility
		if !now.Before(snapshot.fetchedAt.Add(mrSnapshotTTL)) || settingsChanged || visibilityChanged {
			delete(s.items, id)
		}
	}
}

func (s *mrSnapshots) find(scope mrScope, id string) (mrSnapshot, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(scope)
	var result mrSnapshot
	if id != "" {
		if found := s.items[id]; found.scope == scope {
			result = found
		}
	} else {
		for _, snapshot := range s.items {
			if snapshot.scope == scope && (result.id == "" || snapshot.fetchedAt.After(result.fetchedAt)) {
				result = snapshot
			}
		}
	}
	return result, s.revocations[scope.connectionID]
}

func (s *mrSnapshots) save(scope mrScope, version uint64, items []provider.MergeRequest) (mrSnapshot, error) {
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return mrSnapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.revocations[scope.connectionID] != version {
		return mrSnapshot{}, provider.ErrMergeRequestAccessDenied
	}
	snapshot := mrSnapshot{id: hex.EncodeToString(entropy[:]), scope: scope, fetchedAt: s.now().UTC(), items: items}
	s.items[snapshot.id] = snapshot
	return snapshot, nil
}

func (s *mrSnapshots) deny(connectionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revocations[connectionID]++
	for id, snapshot := range s.items {
		if snapshot.scope.connectionID == connectionID {
			delete(s.items, id)
		}
	}
}

func (s *mrSnapshots) confirm(snapshot mrSnapshot, version uint64, stale bool) (mrSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.revocations[snapshot.scope.connectionID] != version {
		return mrSnapshot{}, provider.ErrMergeRequestAccessDenied
	}
	current, ok := s.items[snapshot.id]
	if !ok || !s.now().Before(snapshot.fetchedAt.Add(mrSnapshotTTL)) {
		return mrSnapshot{}, errMRSnapshotExpired
	}
	if stale {
		// Continuations of this snapshot keep the original fetch time and the stale indicator.
		for id, item := range s.items {
			if item.scope == snapshot.scope && !item.fetchedAt.After(snapshot.fetchedAt) {
				item.stale = true
				s.items[id] = item
			}
		}
		current.stale = true
	}
	return current, nil
}

func (s *mrSnapshots) discard(snapshot mrSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.items, snapshot.id)
}

func (s *mrSnapshots) discardActorBoard(actorID, boardID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, snapshot := range s.items {
		if snapshot.scope.actorID == actorID && strings.EqualFold(snapshot.scope.boardID, boardID) {
			delete(s.items, id)
		}
	}
}
