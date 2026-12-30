import { expect, test } from 'vitest'
import { placementsByColumn } from '../src/ticketPlacements'
import type { ServiceProgress } from '../src/controlCenterContracts'

const service = (boardId: string, branches: [string, [string, string?][]][]) => ({
  boardId, branches: branches.map(([branchRef, positions]) =>
    ({ branchRef, positions: positions.map(([columnId, targetId]) => ({ columnId, targetId })) })),
}) as unknown as ServiceProgress

test('同欄同目標的分支合併，多個目標才標為並行', () => {
  const columns = placementsByColumn([
    service('a', [['x', [['uat', 'east'], ['uat', 'west']]], ['y', [['uat', 'east']]], ['old', []]]),
    service('b', [['z', [['uat', 'uat'], ['local']]]]),
  ])
  const view = (id: string) => columns.get(id)?.map(({ service, targetId, branches, parallel }) =>
    [service.boardId, targetId, branches.map(({ branchRef }) => branchRef), parallel])
  expect(view('uat')).toEqual([['a', 'east', ['x', 'y'], true], ['a', 'west', ['x'], true], ['b', 'uat', ['z'], false]])
  expect(view('local')).toEqual([['b', undefined, ['z'], false]])
  expect([...columns.keys()]).toHaveLength(2)
})
