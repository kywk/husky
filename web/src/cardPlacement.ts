import type { Board, MoveCard } from './contracts'
import type { AssignmentChange, DeploymentAssignment, DeploymentLines } from './deploymentLineContracts'
import type { BoardColumn, CardSelection } from './lineBoard'

export type PlacementChange = AssignmentChange | { cardId: string; localOrder: MoveCard }

export function isSamePosition(selected: CardSelection, columnId: string, beforeId: string | undefined,
  lines: Pick<DeploymentLines, 'localListId' | 'revision'>, boardRevision: number) {
  return selected.revision === lines.revision &&
    (columnId !== lines.localListId || selected.boardRevision === boardRevision) &&
    selected.columnId === columnId && selected.nextId === beforeId
}

export function placementChange(selected: CardSelection, column: BoardColumn, localId: string,
  beforeId?: string): PlacementChange | undefined {
  const { card, assignment } = selected.entry
  const input = { expectedRevision: selected.revision, cardId: card.id }
  if (column.location) {
    const destination = { ...column.location, beforeAssignmentId: beforeId }
    return assignment
      ? { ...input, operation: 'move', assignmentId: assignment.id, destinations: [destination] }
      : { ...input, operation: 'add', destinations: [destination] }
  }
  if (column.id !== localId) return
  if (assignment) return { ...input, operation: 'move', assignmentId: assignment.id, destinations: [] }
  return { cardId: card.id, localOrder: {
    expectedRevision: selected.boardRevision, destinationListId: localId, beforeCardId: beforeId,
  } }
}

// Read only the midpoints needed for this pointer position, including after scrolling.
export function insertionIndex(count: number, y: number, midpoint: (index: number) => number) {
  let start = 0
  let end = count
  while (start < end) {
    const index = Math.floor((start + end) / 2)
    if (y < midpoint(index)) end = index
    else start = index + 1
  }
  return start
}

function insertBefore<T extends { id: string }>(items: T[], item: T, beforeId?: string) {
  const index = beforeId ? items.findIndex(({ id }) => id === beforeId) : -1
  return index < 0 ? [...items, item] : [...items.slice(0, index), item, ...items.slice(index)]
}

const sameColumn = (a: DeploymentAssignment, b: DeploymentAssignment) =>
  a.lineId === b.lineId && a.stageId === b.stageId && a.releaseListId === b.releaseListId

/**
 * 寫入完成前先畫出放下的位置。結果只供顯示，修訂版維持不變。
 * 快取的修訂版已前進時代表伺服器結果已到，直接採用伺服器內容。
 */
export function previewPlacement(board: Board, lines: DeploymentLines, change?: PlacementChange) {
  if (!change) return { board, lines }
  if ('localOrder' in change) {
    const { destinationListId, beforeCardId, expectedRevision } = change.localOrder
    if (expectedRevision !== board.revision) return { board, lines }
    return { lines, board: { ...board, lists: board.lists.map((list) => {
      const card = list.id === destinationListId ? list.cards.find(({ id }) => id === change.cardId) : undefined
      return card ? { ...list, cards: insertBefore(list.cards.filter((item) => item !== card), card, beforeCardId) } : list
    }) } }
  }
  if (change.expectedRevision !== lines.revision) return { board, lines }
  let assignments = change.operation === 'move'
    ? lines.assignments.filter(({ id }) => id !== change.assignmentId) : lines.assignments
  change.destinations.forEach(({ beforeAssignmentId, ...location }, index) => {
    const placed: DeploymentAssignment = { ...location, cardId: change.cardId, position: 0,
      id: change.operation === 'move' ? change.assignmentId : `pending-${change.cardId}-${index}` }
    const column = insertBefore(assignments.filter((item) => sameColumn(item, placed))
      .sort((a, b) => a.position - b.position), placed, beforeAssignmentId)
      .map((item, position) => item.position === position ? item : { ...item, position })
    assignments = [...assignments.filter((item) => !sameColumn(item, placed)), ...column]
  })
  return { board, lines: { ...lines, assignments } }
}
