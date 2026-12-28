package controlcenter

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/store"
)

type matrix struct {
	metadata map[string]store.TicketMetadata
	boards   []boardTopology
	columns  []Column
	targets  map[string][]*deploymentTarget
	branches map[string][]branchRecord
}

func readMatrix(ctx context.Context, db orchestration.Queryer, workspace string, ids []string) (matrix, error) {
	boards, err := readBoards(ctx, db, workspace, ids)
	if err != nil {
		return matrix{}, err
	}
	if len(boards) != len(ids) {
		return matrix{}, snapshotScopeChanged
	}
	targets, err := readTargets(ctx, db, ids, boards)
	if err != nil {
		return matrix{}, err
	}
	if err := readMembers(ctx, db, targets); err != nil {
		return matrix{}, err
	}
	branches, err := readBranches(ctx, db, ids)
	if err != nil {
		return matrix{}, err
	}
	m := matrix{boards: boards, columns: matrixColumns(targets),
		targets: make(map[string][]*deploymentTarget), branches: make(map[string][]branchRecord)}
	keys := map[string]bool{}
	for scope, target := range targets {
		for _, version := range []versionMembers{target.members, target.last} {
			for _, branch := range version.branches {
				keys[branch.ticketKey] = true
			}
		}
		m.targets[scope.boardID] = append(m.targets[scope.boardID], target)
	}
	for _, group := range m.targets {
		slices.SortFunc(group, func(a, b *deploymentTarget) int {
			return strings.Compare(a.Target.TargetID, b.Target.TargetID)
		})
	}
	for _, branch := range branches {
		keys[branch.ticketKey] = true
		m.branches[branch.boardID] = append(m.branches[branch.boardID], branch)
	}
	delete(keys, "")
	m.metadata, err = store.ReadTicketMetadata(ctx, db, workspace, sortedKeys(keys))
	return m, err
}

type branchEvidence struct {
	branchRecord
	current []*deploymentTarget
	unknown bool
}

func branchesByEvidence(records []branchRecord, targets []*deploymentTarget) map[branchIdentity]*branchEvidence {
	return ticketEvidence(records, targets, nil)
}

// nil 表示全部主單。只篩分支，仍須核對所有目標是否有無法歸屬的部署。
func ticketEvidence(records []branchRecord, targets []*deploymentTarget, selected map[string]bool) map[branchIdentity]*branchEvidence {
	size := len(records)
	if selected != nil {
		size = min(size, len(selected))
	}
	branches := make(map[branchIdentity]*branchEvidence, size)
	byEnvironment := make(map[string]*deploymentTarget, len(targets))
	for _, target := range targets {
		byEnvironment[target.Target.Environment] = target
	}
	uncertain := func(environments []string) bool {
		for _, environment := range environments {
			if target := byEnvironment[environment]; target != nil && !target.exact() {
				return true
			}
		}
		return false
	}
	var legacy []branchIdentity
	for _, record := range records {
		if selected != nil && !selected[record.ticketKey] {
			continue
		}
		if record.cardID == "" {
			legacy = append(legacy, record.branchIdentity)
			continue
		}
		branches[record.branchIdentity] = &branchEvidence{
			branchRecord: record,
			unknown:      uncertain(record.deployed) || uncertain(record.possible),
		}
	}
	unresolvedMembership := false
	for _, target := range targets {
		if !target.exact() {
			unresolvedMembership = unresolvedMembership || target.unresolvedMembership()
			for _, identity := range target.last.branches {
				if selected != nil && !selected[identity.ticketKey] {
					continue
				}
				branch := getBranch(branches, identity)
				branch.unknown = true
				branch.deployed = append(branch.deployed, target.Target.Environment)
			}
		}
		for _, identity := range target.members.branches {
			if selected != nil && !selected[identity.ticketKey] {
				continue
			}
			branch := getBranch(branches, identity)
			branch.current = append(branch.current, target)
			branch.unknown = branch.unknown || !target.exact()
		}
	}

	if unresolvedMembership {
		for _, branch := range branches {
			branch.unknown = branch.unknown || branch.active
		}
	}
	// Build the secondary index only for boards with old archives missing card IDs.
	if len(legacy) > 0 {
		attachLegacyArchives(branches, legacy)
	}
	return branches
}

// 舊封存沒有卡片 ID，只能以單號與分支對到已知分支；都對不到時自成一筆。
func attachLegacyArchives(branches map[branchIdentity]*branchEvidence, legacy []branchIdentity) {
	type branchRef struct{ ticketKey, ref string }
	identified := make(map[branchRef][]*branchEvidence)
	for _, branch := range branches {
		if branch.visible() {
			ref := branchRef{branch.ticketKey, branch.branchRef}
			identified[ref] = append(identified[ref], branch)
		}
	}
	for _, record := range legacy {
		ref := branchRef{record.ticketKey, record.branchRef}
		for _, branch := range identified[ref] {
			branch.archived = true
		}
		if len(identified[ref]) == 0 {
			getBranch(branches, record).archived = true
		}
	}
}

func getBranch(branches map[branchIdentity]*branchEvidence, identity branchIdentity) *branchEvidence {
	if branches[identity] == nil {
		branches[identity] = &branchEvidence{branchRecord: branchRecord{branchIdentity: identity}}
	}
	return branches[identity]
}

func (b branchEvidence) visible() bool {
	return b.active || b.archived || len(b.deployed) > 0 || len(b.current) > 0
}

func (t deploymentTarget) exact() bool {
	return t.State == domain.EnvironmentEmpty || (t.Current != nil && t.members.complete)
}

// 有部署但成員不完整時，無法排除看板上任何活動分支已在該目標上。
func (t deploymentTarget) unresolvedMembership() bool {
	if t.Current != nil {
		return t.unattributed || !t.members.complete
	}
	return t.unattributed || (t.LastSuccessful != nil && !t.last.complete)
}

func (b branchEvidence) state() string {
	switch {
	case len(b.current) > 0:
		return "confirmed"
	case b.unknown:
		return "unknown"
	case b.archived || len(b.deployed) > 0:
		return "not_current"
	default:
		return "local"
	}
}

func (b branchEvidence) progress(promotions map[string]map[targetPair]bool) BranchProgress {
	progress := BranchProgress{CardID: b.cardID, BranchRef: b.branchRef, State: b.state(), Positions: []Position{}}
	switch progress.State {
	case "confirmed":
		for _, target := range b.current {
			if !superseded(target, b.current, promotions) {
				progress.Positions = append(progress.Positions, target.position())
			}
		}
	case "local":
		progress.Positions = append(progress.Positions, Position{ColumnID: "local"})
	}
	return progress
}

func superseded(target *deploymentTarget, confirmed []*deploymentTarget, promotions map[string]map[targetPair]bool) bool {
	if len(target.stages) == 0 {
		return false
	}
	for _, stage := range target.stages {
		advanced := slices.ContainsFunc(confirmed, func(other *deploymentTarget) bool {
			return promotions[stage.lineID][targetPair{target.Target.TargetID, other.Target.TargetID}]
		})
		if !advanced {
			return false
		}
	}
	return true
}

func (m matrix) ticketRows() []TicketRow {
	byTicket := make(map[string]*TicketRow)
	firstComparable := make(map[string][]string)
	for _, board := range m.boards {
		targets := m.targets[board.BoardID]
		promotions := board.promotions(targets)
		branches := branchesByEvidence(m.branches[board.BoardID], targets)
		byKey := make(map[string][]*branchEvidence)
		for _, branch := range branches {
			if branch.visible() {
				byKey[branch.ticketKey] = append(byKey[branch.ticketKey], branch)
			}
		}
		for key, group := range byKey {
			slices.SortFunc(group, func(a, b *branchEvidence) int {
				return cmp.Or(strings.Compare(a.branchRef, b.branchRef), strings.Compare(a.cardID, b.cardID))
			})
			service := ServiceProgress{Service: board.Service, Branches: make([]BranchProgress, 0, len(group))}
			comparable := true
			positions := make(map[string]bool)
			for _, branch := range group {
				progress := branch.progress(promotions)
				service.Branches = append(service.Branches, progress)
				hasComparablePosition := false
				for _, position := range progress.Positions {
					if !strings.HasPrefix(position.ColumnID, "target:") {
						positions[position.ColumnID] = true
						hasComparablePosition = true
					}
				}
				comparable = comparable && !branch.unknown && hasComparablePosition
			}
			if byTicket[key] == nil {
				byTicket[key] = &TicketRow{TicketRef: TicketRef{TicketKey: key, TicketFields: m.metadata[key].TicketFields}}
			}
			row := byTicket[key]
			row.Services = append(row.Services, service)
			if comparable {
				columns := sortedKeys(positions)
				if first, ok := firstComparable[key]; ok {
					row.Different = row.Different || !slices.Equal(first, columns)
				} else {
					firstComparable[key] = columns
				}
			}
		}
	}
	rows := make([]TicketRow, 0, len(byTicket))
	for _, key := range slices.Backward(sortedKeys(byTicket)) {
		rows = append(rows, *byTicket[key])
	}
	return rows
}

func (m matrix) overviewTickets() (int, map[string][]string) {
	activeOrDeployed := make(map[string]bool)
	local := make(map[string][]string)
	for _, board := range m.boards {
		localKeys := make(map[string]bool)
		for _, branch := range branchesByEvidence(m.branches[board.BoardID], m.targets[board.BoardID]) {
			if branch.active || len(branch.current) > 0 {
				activeOrDeployed[branch.ticketKey] = true
			}
			if branch.active && branch.state() == "local" {
				localKeys[branch.ticketKey] = true
			}
		}
		keys := sortedKeys(localKeys)
		slices.Reverse(keys)
		local[board.BoardID] = keys
	}
	return len(activeOrDeployed), local
}

const previewLimit = 5

func (m matrix) overviewRows(local map[string][]string) ([]OverviewRow, snapshotContents) {
	rows := make([]OverviewRow, 0, len(m.boards))
	contents := newSnapshotContents()
	contents.metadata = m.metadata
	for _, board := range m.boards {
		row := OverviewRow{Service: board.Service, Cells: make([]Cell, 0, len(m.columns))}
		byColumn := make(map[string][]*deploymentTarget)
		for _, target := range m.targets[board.BoardID] {
			byColumn[target.Column.ID] = append(byColumn[target.Column.ID], target)
		}
		for _, column := range m.columns {
			scope := cellScope(board.BoardID, column.ID, "")
			cell := Cell{ColumnID: column.ID, Coverage: "unconfigured", Preview: []TicketRef{}, Targets: []Target{}}
			switch {
			case column.Kind == "local":
				cell.Coverage = "complete"
				cell.TotalTickets, cell.Preview = contents.addTickets(scope, local[board.BoardID])
			case len(byColumn[column.ID]) > 0:
				populateCell(&cell, &contents, board.BoardID, byColumn[column.ID])
			}
			row.Cells = append(row.Cells, cell)
		}
		rows = append(rows, row)
	}
	return rows, contents
}

func populateCell(cell *Cell, contents *snapshotContents, boardID string, targets []*deploymentTarget) {
	var union []string
	seenInCell := make(map[string]bool)
	complete, known := true, false
	for _, target := range targets {
		cell.Targets = append(cell.Targets, target.Target)
		var keys []string
		seenInTarget := make(map[string]bool)
		for _, branch := range target.members.branches {
			if !seenInTarget[branch.ticketKey] {
				seenInTarget[branch.ticketKey] = true
				keys = append(keys, branch.ticketKey)
			}
			if !seenInCell[branch.ticketKey] {
				seenInCell[branch.ticketKey] = true
				union = append(union, branch.ticketKey)
			}
		}
		exact := target.exact()
		complete = complete && exact
		known = known || exact || target.Current != nil
		scope := cellScope(boardID, cell.ColumnID, target.Target.TargetID)
		if exact {
			contents.addTickets(scope, keys)
		} else {
			contents.addScope(scope, nil)
		}
	}
	scope := cellScope(boardID, cell.ColumnID, "")
	switch {
	case complete:
		cell.Coverage = "complete"
		cell.TotalTickets, cell.Preview = contents.addTickets(scope, union)
	case known:
		cell.Coverage = "partial"
		cell.Preview = contents.ticketPreview(union)
		contents.addScope(scope, nil)
	default:
		cell.Coverage = "unknown"
		contents.addScope(scope, nil)
	}
}

func sortedKeys[V any](set map[string]V) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func (m *snapshotContents) ticketPreview(keys []string) []TicketRef {
	preview := make([]TicketRef, 0, min(len(keys), previewLimit))
	for _, key := range keys[:min(len(keys), previewLimit)] {
		preview = append(preview, TicketRef{TicketKey: key, TicketFields: m.metadata[key].TicketFields})
	}
	return preview
}
