import type { MoveCard } from './contracts'
import type { AssignmentChange, DeploymentLines } from './deploymentLineContracts'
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
