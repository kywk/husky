import { expect, test } from 'vitest'
import { insertionIndex, isSamePosition, placementChange } from '../src/cardPlacement'
import { buildBoardColumns, type CardSelection } from '../src/lineBoard'
import { deploying, lineView } from '../tests/fixtures'

const lines = lineView(deploying, 13)
const { local, byLine } = buildBoardColumns(deploying, lines)
const [dev, , batch, , release] = byLine.get('default')!
const selected: CardSelection = {
  entry: batch.entries[0], columnId: batch.id, revision: 13, boardRevision: 7,
}
const { card } = selected.entry
const inbox = { ...selected, entry: { card }, columnId: local.id, nextId: 'next' }

test('LOCAL 原位須同時符合兩個修訂，部署線只比較指派修訂', () => {
  expect(isSamePosition(inbox, local.id, 'next', lines, 7)).toBe(true)
  expect(isSamePosition(inbox, local.id, 'next', lines, 8)).toBe(false)
  expect(isSamePosition(inbox, local.id, 'next', lineView(), 7)).toBe(false)
  expect(isSamePosition(inbox, local.id, undefined, lines, 7)).toBe(false)
  expect(isSamePosition(selected, batch.id, undefined, lines, 8)).toBe(true)
  expect(isSamePosition(selected, dev.id, undefined, lines, 7)).toBe(false)
  expect(isSamePosition(selected, batch.id, undefined, lineView(), 7)).toBe(false)
})

test('LOCAL 排序用來源卡，退回 LOCAL 只移除所選指派', () => {
  expect(placementChange(inbox, local, local.id, 'other')).toStrictEqual({
    cardId: card.id, localOrder: { expectedRevision: 7, destinationListId: local.id, beforeCardId: 'other' },
  })
  expect(placementChange(selected, local, local.id)).toStrictEqual({
    cardId: card.id, expectedRevision: 13, operation: 'move', assignmentId: 'assignment-card-pay-124', destinations: [],
  })
})

test('進入批次保留批次位置，跨欄使用指派 ID，不寫入正式發版欄', () => {
  expect(placementChange(inbox, batch, local.id, 'first')).toStrictEqual({
    cardId: card.id, expectedRevision: 13, operation: 'add',
    destinations: [{ lineId: 'default', stageId: 'uat', releaseListId: 'release-a', beforeAssignmentId: 'first' }],
  })
  expect(placementChange(selected, dev, local.id)).toStrictEqual({
    cardId: card.id, expectedRevision: 13, operation: 'move', assignmentId: 'assignment-card-pay-124',
    destinations: [{ lineId: 'default', stageId: 'dev', beforeAssignmentId: undefined }],
  })
  expect(placementChange(selected, release, local.id)).toBeUndefined()
})

test('空欄不讀位置，指標等於中點時插入該卡之後', () => {
  expect(insertionIndex(0, 0, () => { throw new Error('empty') })).toBe(0)
  const midpoint = (index: number) => [10, 35, 60][index]
  expect([9, 10, 34, 35, 60, 61].map(y => insertionIndex(3, y, midpoint))).toEqual([0, 1, 1, 2, 3, 3])
})
