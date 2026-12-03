package board

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"husky/internal/domain"
	"husky/internal/store"
)

type cc01Fixture struct {
	Workspaces []cc01Workspace `json:"workspaces"`
	Expected   struct {
		Overview struct {
			SixTicketCell cc01Cell `json:"sixTicketCell"`
			LocalCell     cc01Cell `json:"localCell"`
			UnknownCell   cc01Cell `json:"unknownCell"`
			Warning       struct {
				cc01TargetScope
				RunID  string `json:"runId"`
				CardID string `json:"cardId"`
			} `json:"warning"`
		} `json:"overview"`
		Progress  []cc01ProgressRow `json:"progress"`
		Isolation struct {
			cc01TargetScope
			VisibleBoardIDs      []string `json:"visibleBoardIds"`
			ForeignWorkspaceID   string   `json:"foreignWorkspaceId"`
			ForeignBoardID       string   `json:"foreignBoardId"`
			ForeignSnapshotRunID string   `json:"foreignSnapshotRunId"`
			TicketKey            string   `json:"ticketKey"`
		} `json:"isolation"`
	} `json:"expected"`
}

type cc01Workspace struct {
	store.Workspace
	Boards []cc01Board `json:"boards"`
}

type cc01Board struct {
	store.Board
	Cards   []cc01Card   `json:"cards"`
	Targets []cc01Target `json:"targets"`
}

type cc01Card struct {
	ID           string `json:"id"`
	TicketKey    string `json:"ticketKey"`
	BranchRef    string `json:"branchRef"`
	PlannedStage string `json:"plannedStage"`
}

type cc01Target struct {
	ID             string                  `json:"id"`
	Environment    domain.Environment      `json:"environment"`
	State          domain.EnvironmentState `json:"state"`
	Current        *cc01Version            `json:"current"`
	LastSuccessful *cc01Version            `json:"lastSuccessful"`
	LatestRun      *struct {
		ID     string             `json:"id"`
		Status domain.RunStatus   `json:"status"`
		Steps  []domain.MergeStep `json:"steps"`
	} `json:"latestRun"`
}

type cc01Version struct {
	domain.DeploymentEvidence
	RunID   string   `json:"runId"`
	CardIDs []string `json:"cardIds"` // Effective contents of the verified snapshot, including inherited cards.
}

type cc01TargetScope struct {
	WorkspaceID string `json:"workspaceId"`
	BoardID     string `json:"boardId"`
	TargetID    string `json:"targetId"`
}

type cc01Cell struct {
	cc01TargetScope
	State               string   `json:"state"`
	SnapshotRunID       *string  `json:"snapshotRunId"`
	LastSuccessfulRunID string   `json:"lastSuccessfulRunId"`
	Total               *int     `json:"total"`
	Preview             []string `json:"preview"`
	Pages               []struct {
		SnapshotRunID string   `json:"snapshotRunId"`
		Cursor        *string  `json:"cursor"`
		NextCursor    *string  `json:"nextCursor"`
		Items         []string `json:"items"`
	} `json:"pages"`
}

type cc01ProgressRow struct {
	WorkspaceID string `json:"workspaceId"`
	TicketKey   string `json:"ticketKey"`
	Different   bool   `json:"different"`
	Services    []struct {
		BoardID     string             `json:"boardId"`
		TargetID    string             `json:"targetId"`
		Environment domain.Environment `json:"environment"`
		CardIDs     []string           `json:"cardIds"`
	} `json:"services"`
}

func loadCC01Fixture(t testing.TB) cc01Fixture {
	t.Helper()
	const path = "../../docs/api/control-center-cc01.json"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture cc01Fixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return fixture
}

func (f cc01Fixture) boards(workspaceID string) []cc01Board {
	for _, workspace := range f.Workspaces {
		if workspace.ID == workspaceID {
			return workspace.Boards
		}
	}
	return nil
}

func (f cc01Fixture) board(t testing.TB, workspaceID, boardID string) cc01Board {
	t.Helper()
	for _, board := range f.boards(workspaceID) {
		if board.ID == boardID && board.WorkspaceID == workspaceID {
			return board
		}
	}
	t.Fatalf("workspace %s has no board %s", workspaceID, boardID)
	return cc01Board{}
}

func (b cc01Board) target(t testing.TB, id string) cc01Target {
	t.Helper()
	for _, target := range b.Targets {
		if target.ID == id {
			return target
		}
	}
	t.Fatalf("board %s has no target %s", b.ID, id)
	return cc01Target{}
}

func (b cc01Board) card(t testing.TB, id string) cc01Card {
	t.Helper()
	for _, card := range b.Cards {
		if card.ID == id && card.TicketKey != "" && strings.HasPrefix(card.BranchRef, "refs/heads/") {
			return card
		}
	}
	t.Fatalf("board %s has no complete card %s", b.ID, id)
	return cc01Card{}
}

func requireCC01Version(t testing.TB, board cc01Board, target cc01Target, version *cc01Version) {
	t.Helper()
	if version == nil || version.Environment != target.Environment || version.RunID == "" || len(version.CardIDs) == 0 ||
		len(version.SHA) != 40 || version.ArtifactID == "" || version.DeploymentID == "" || version.DeployedAt.IsZero() ||
		version.Pipeline.ID == "" || !strings.HasSuffix(version.Pipeline.URL, "/"+board.Repository.Path+"/-/pipelines/"+version.Pipeline.ID) {
		t.Fatalf("board %s target %s has incomplete deployment evidence: %+v", board.ID, target.ID, version)
	}
}

func TestCC01Fixture(t *testing.T) {
	fixture := loadCC01Fixture(t)
	t.Run("CC-AC02/overview and pages", func(t *testing.T) {
		cell := fixture.Expected.Overview.SixTicketCell
		board := fixture.board(t, cell.WorkspaceID, cell.BoardID)
		target := board.target(t, cell.TargetID)
		requireCC01Version(t, board, target, target.Current)
		if target.State != domain.EnvironmentConfirmed || cell.State != string(target.State) ||
			cell.SnapshotRunID == nil || *cell.SnapshotRunID != target.Current.RunID {
			t.Fatalf("cell %+v must use the verified current run %s", cell, target.Current.RunID)
		}
		var keys []string
		for _, id := range target.Current.CardIDs {
			key := board.card(t, id).TicketKey
			if !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		}
		if len(target.Current.CardIDs) != 7 || len(keys) != 6 || cell.Total == nil || *cell.Total != len(keys) ||
			!slices.Equal(cell.Preview, keys[:5]) || len(cell.Pages) != 2 {
			t.Fatalf("want six distinct tickets, five in preview and two pages: %+v, snapshot tickets %v", cell, keys)
		}
		first, second := cell.Pages[0], cell.Pages[1]
		if first.SnapshotRunID != *cell.SnapshotRunID || second.SnapshotRunID != *cell.SnapshotRunID ||
			first.Cursor != nil || first.NextCursor == nil || *first.NextCursor == "" || second.Cursor == nil ||
			*first.NextCursor != *second.Cursor || second.NextCursor != nil ||
			!slices.Equal(first.Items, cell.Preview) || !slices.Equal(second.Items, keys[5:]) {
			t.Fatalf("pages must cover the same snapshot once: %+v", cell.Pages)
		}

		warning := fixture.Expected.Overview.Warning
		latest := target.LatestRun
		if warning.cc01TargetScope != cell.cc01TargetScope || latest == nil || latest.ID != warning.RunID ||
			latest.ID == target.Current.RunID || latest.Status != domain.RunBlocked ||
			!slices.ContainsFunc(latest.Steps, func(step domain.MergeStep) bool {
				return step.Kind == domain.StepCard && step.CardID == warning.CardID && step.Status == domain.StepConflict
			}) {
			t.Fatalf("warning must locate the newer conflict without replacing the current run: %+v", warning)
		}
		board.card(t, warning.CardID)
	})

	t.Run("CC-AC02/unknown and LOCAL", func(t *testing.T) {
		unknown := fixture.Expected.Overview.UnknownCell
		board := fixture.board(t, unknown.WorkspaceID, unknown.BoardID)
		target := board.target(t, unknown.TargetID)
		requireCC01Version(t, board, target, target.LastSuccessful)
		if target.State != domain.EnvironmentUnknown || target.Current != nil || unknown.State != string(target.State) ||
			unknown.SnapshotRunID != nil || unknown.Total != nil || unknown.Preview == nil || len(unknown.Preview) != 0 ||
			unknown.LastSuccessfulRunID != target.LastSuccessful.RunID || target.LatestRun == nil ||
			target.LatestRun.Status != domain.RunAwaitingReconciliation || target.LatestRun.ID == target.LastSuccessful.RunID {
			t.Fatalf("unknown state must retain only the last successful evidence: %+v, %+v", unknown, target)
		}

		local := fixture.Expected.Overview.LocalCell
		if local.WorkspaceID != board.WorkspaceID || local.BoardID != board.ID || local.TargetID != "local" ||
			local.State != "local" || local.SnapshotRunID != nil {
			t.Fatalf("LOCAL must be scoped to the same board as the unknown target: %+v", local)
		}
		deployed := make(map[string]bool)
		for _, target := range board.Targets {
			for _, version := range []*cc01Version{target.Current, target.LastSuccessful} {
				if version == nil {
					continue
				}
				for _, id := range version.CardIDs {
					deployed[board.card(t, id).ID] = true
				}
			}
		}
		var keys []string
		for _, card := range board.Cards {
			if card.PlannedStage == "LOCAL" && !deployed[card.ID] {
				keys = append(keys, card.TicketKey)
			}
		}
		if local.Total == nil || *local.Total != 1 || !slices.Equal(keys, []string{"COM-241"}) || !slices.Equal(local.Preview, keys) {
			t.Fatalf("LOCAL must list only the card without deployment evidence: %+v, tickets %v", local, keys)
		}
	})

	t.Run("CC-AC03/progress by ticket", func(t *testing.T) {
		seen := make(map[[2]string]bool)
		for _, row := range fixture.Expected.Progress {
			key := [2]string{row.WorkspaceID, row.TicketKey}
			if seen[key] {
				t.Fatalf("duplicate progress row %v", key)
			}
			seen[key] = true
			cardsByBoard := make(map[string][]string)
			for _, board := range fixture.boards(row.WorkspaceID) {
				for _, card := range board.Cards {
					if card.TicketKey == row.TicketKey {
						cardsByBoard[board.ID] = append(cardsByBoard[board.ID], card.ID)
					}
				}
			}
			environments := make(map[domain.Environment]bool)
			for _, service := range row.Services {
				board := fixture.board(t, row.WorkspaceID, service.BoardID)
				target := board.target(t, service.TargetID)
				requireCC01Version(t, board, target, target.Current)
				if target.State != domain.EnvironmentConfirmed || service.Environment != target.Environment ||
					len(service.CardIDs) == 0 || !slices.Equal(service.CardIDs, cardsByBoard[board.ID]) {
					t.Fatalf("row %v has incorrect service or card references: %+v", key, service)
				}
				for _, id := range service.CardIDs {
					if !slices.Contains(target.Current.CardIDs, id) {
						t.Fatalf("card %s is absent from snapshot %s", id, target.Current.RunID)
					}
				}
				delete(cardsByBoard, board.ID)
				environments[service.Environment] = true
			}
			if len(cardsByBoard) != 0 || row.Different != (len(environments) > 1) {
				t.Fatalf("row %v has incorrect grouping or progress filter: %+v", key, row)
			}
		}
		for _, key := range [][2]string{{"commerce", "COM-248"}, {"commerce", "COM-247"}, {"identity", "COM-248"}} {
			if !seen[key] {
				t.Fatalf("missing progress row %v", key)
			}
		}
	})

	t.Run("workspace isolation", func(t *testing.T) {
		scope := fixture.Expected.Isolation
		visible := fixture.boards(scope.WorkspaceID)
		var ids []string
		for _, board := range visible {
			if board.WorkspaceID != scope.WorkspaceID || board.ID == scope.ForeignBoardID {
				t.Fatalf("foreign board in the selected workspace: %+v", board.Board)
			}
			ids = append(ids, board.ID)
		}
		if len(fixture.Workspaces) != 2 || scope.WorkspaceID == scope.ForeignWorkspaceID || !slices.Equal(ids, scope.VisibleBoardIDs) {
			t.Fatalf("incorrect workspace visibility: %v", ids)
		}
		local := fixture.board(t, scope.WorkspaceID, scope.BoardID)
		foreign := fixture.board(t, scope.ForeignWorkspaceID, scope.ForeignBoardID)
		if local.Name != "CMS" || local.Name != foreign.Name || local.Repository.RepositoryID == foreign.Repository.RepositoryID ||
			local.ID == foreign.ID || local.Repository.Path == foreign.Repository.Path {
			t.Fatalf("want same service name in distinct repositories: %+v, %+v", local.Board, foreign.Board)
		}
		localTarget, foreignTarget := local.target(t, scope.TargetID), foreign.target(t, scope.TargetID)
		requireCC01Version(t, local, localTarget, localTarget.Current)
		requireCC01Version(t, foreign, foreignTarget, foreignTarget.Current)
		if foreignTarget.Current.RunID != scope.ForeignSnapshotRunID || localTarget.Current.RunID == scope.ForeignSnapshotRunID ||
			slices.Contains(localTarget.Current.CardIDs, foreignTarget.Current.CardIDs[0]) {
			t.Fatalf("snapshot and its cards must belong to the requested board and target")
		}
		localCard, foreignCard := local.card(t, localTarget.Current.CardIDs[0]), foreign.card(t, foreignTarget.Current.CardIDs[0])
		if scope.TicketKey != "COM-248" || localCard.TicketKey != scope.TicketKey || foreignCard.TicketKey != scope.TicketKey ||
			localCard.BranchRef != foreignCard.BranchRef || localCard.ID == foreignCard.ID {
			t.Fatalf("want the same ticket and branch with distinct card IDs: %+v, %+v", localCard, foreignCard)
		}
	})
}
