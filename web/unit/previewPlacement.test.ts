import { describe, expect, it } from 'vitest'
import { previewPlacement } from '../src/cardPlacement'
import type { Board } from '../src/contracts'
import type { DeploymentAssignment, DeploymentLines } from '../src/deploymentLineContracts'

const assignment = (id: string, stageId: string, position: number): DeploymentAssignment =>
  ({ id, cardId: `card-${id}`, lineId: 'main', stageId, position })
const lines = { revision: 4, localListId: 'local', assignments: [
  assignment('a', 'dev', 0), assignment('b', 'dev', 1), assignment('c', 'sit', 0),
] } as unknown as DeploymentLines
const board = { revision: 9, lists: [{ id: 'local', cards: [{ id: 'x' }, { id: 'y' }, { id: 'z' }] }] } as unknown as Board
const column = (view: DeploymentLines, stageId: string) => view.assignments.filter((item) => item.stageId === stageId)
  .sort((a, b) => a.position - b.position).map(({ id }) => id)

describe('previewPlacement', () => {
  it('跨欄移到指定卡片之前，來源與修訂版不變', () => {
    const { lines: view } = previewPlacement(board, lines, { expectedRevision: 4, cardId: 'card-a', operation: 'move',
      assignmentId: 'a', destinations: [{ lineId: 'main', stageId: 'sit', beforeAssignmentId: 'c' }] })
    expect(column(view, 'sit')).toEqual(['a', 'c'])
    expect(column(view, 'dev')).toEqual(['b'])
    expect(view.revision).toBe(4)
    expect(column(lines, 'dev')).toEqual(['a', 'b'])
  })

  it('同欄移到末尾', () => {
    const { lines: view } = previewPlacement(board, lines, { expectedRevision: 4, cardId: 'card-a', operation: 'move',
      assignmentId: 'a', destinations: [{ lineId: 'main', stageId: 'dev' }] })
    expect(column(view, 'dev')).toEqual(['b', 'a'])
  })

  it('移回 local 時移除指派，新增時保留原指派', () => {
    const removed = previewPlacement(board, lines, { expectedRevision: 4, cardId: 'card-c', operation: 'move', assignmentId: 'c', destinations: [] })
    expect(column(removed.lines, 'sit')).toEqual([])
    const added = previewPlacement(board, lines, { expectedRevision: 4, cardId: 'card-a', operation: 'add',
      destinations: [{ lineId: 'main', stageId: 'sit' }] })
    expect(column(added.lines, 'dev')).toEqual(['a', 'b'])
    expect(column(added.lines, 'sit')).toEqual(['c', 'pending-card-a-0'])
  })

  it('local 內調整順序', () => {
    const { board: view } = previewPlacement(board, lines, { cardId: 'z', localOrder: { expectedRevision: 9, destinationListId: 'local', beforeCardId: 'x' } })
    expect(view.lists[0].cards.map(({ id }) => id)).toEqual(['z', 'x', 'y'])
  })

  it('伺服器結果已進入快取後不再套用預覽', () => {
    const change = { expectedRevision: 3, cardId: 'card-a', operation: 'move' as const, assignmentId: 'a', destinations: [] as [] }
    expect(previewPlacement(board, lines, change).lines).toBe(lines)
    expect(previewPlacement(board, lines, { cardId: 'z', localOrder: { expectedRevision: 8, destinationListId: 'local' } }).board).toBe(board)
  })
})
