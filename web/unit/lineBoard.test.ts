import { expect, test } from 'vitest'
import { deploying, lineView } from '../tests/fixtures'
import { batchesByTarget, buildBoardColumns, entryId, filterColumns, selectBoardLine, verificationStages } from '../src/lineBoard'

test('批次依發佈線及階段對應實體目標，共用目標保留原順序', () => {
  const data = lineView()
  const primary = data.lines[0]
  primary.stages[3].targetId = 'prod'
  data.lines.push({ ...primary, id: 'hotfix', stages: primary.stages.map(stage =>
    stage.id === 'uat' ? { ...stage, targetId: 'verify' } : stage) })
  data.releaseBatches[1].lineId = 'hotfix'
  const [first, second] = data.releaseBatches
  const groups = batchesByTarget(data)
  expect(groups.get('uat')?.verification).toEqual([first])
  expect(groups.get('verify')?.verification).toEqual([second])
  expect(groups.get('prod')?.release).toEqual([first, second])
})

test('依批次及指派位置排序，已指派來源離開 LOCAL，忽略缺失來源', () => {
  const data = lineView()
  const board = structuredClone(deploying)
  const card = { ...board.lists[3].cards[0], id: 'local-card' }
  board.lists[0].cards.push(card)
  const first = data.assignments.find(a => a.releaseListId === 'release-a')!
  first.position = 1
  data.releaseBatches.reverse()
  data.assignments.push(
    { ...first, cardId: card.id, id: 'extra', position: 0 },
    { ...first, cardId: 'missing', id: 'orphan' },
  )
  const { local, byLine } = buildBoardColumns(board, data)
  expect(local.entries.map(entryId)).not.toContain(card.id)
  const columns = byLine.get('default')!
  expect(columns.filter(c => c.batch).map(c => c.batch?.id)).toEqual(['release-a', 'release-b'])
  expect(columns.find(c => c.batch?.id === 'release-a')!.entries.map(entryId)).toEqual(['extra', first.id])
  expect(columns.at(-1)?.location).toBeUndefined()
})

test('只取最後發版前的部署階段，無發版時回傳空陣列', () => {
  const line = lineView().lines[0]
  const [dev, sit, uat, release] = line.stages
  expect(verificationStages({ ...line, stages: [dev, release, sit, release, uat] })).toEqual([dev, sit])
  expect(verificationStages({ ...line, stages: [dev] })).toEqual([])
})

test('深連結優先採指定線，再按發佈線順序選擇卡片指派', () => {
  const data = lineView()
  const primary = data.lines[0]
  const patch = { ...primary, id: 'patch' }
  const next = { ...primary, id: 'next' }
  data.lines = [primary, patch, next]
  const source = data.assignments[0]
  data.assignments = [
    { ...source, id: 'a', lineId: next.id },
    { ...source, id: 'b', lineId: patch.id },
  ]
  expect(selectBoardLine(data, primary.id, source.cardId, 'a')).toBe(primary)
  expect(selectBoardLine(data, null, source.cardId, null)).toBe(patch)
  expect(selectBoardLine(data, 'gone', source.cardId, 'a')).toBe(next)
  expect(selectBoardLine(data, null, 'other', 'b')).toBe(primary)
  expect(selectBoardLine(data, null, source.cardId, 'gone')).toBe(primary)
  data.assignments.push({ ...source, id: 'c', lineId: primary.id })
  expect(selectBoardLine(data, null, source.cardId, null)).toBe(primary)
  expect(selectBoardLine(data, null, source.cardId, 'b')).toBe(patch)
  expect(selectBoardLine({ ...data, lines: [] }, null, null, null)).toBeUndefined()
})

test('篩選同時比對單號與分支，異常只看目前 SHA 的衝突與已刪除分支', () => {
  const card = (id: string, sha: string, extra = {}) =>
    ({ card: { ...deploying.lists[3].cards[0], id, sha, ticketKey: `PAY-${id}`, branchRef: `refs/heads/feat/${id}`, branchPresent: true, ...extra } })
  const list = deploying.lists[3]
  const columns = [{ id: 'c', name: 'UAT', legacyList: list, entries: [
    card('1', 'a'), card('2', 'new'), card('3', 'c', { branchPresent: false }), card('4', 'd', { ticketKey: undefined }),
  ] }]
  const step = (cardId: string, inputSha: string, status: string) => ({ cardId, inputSha, status })
  const runs = new Map([[list.id, { steps: [step('1', 'a', 'conflict'), step('2', 'old', 'conflict'), step('4', 'd', 'merged')] }]]) as never
  const ids = (term: string, abnormal: boolean) =>
    filterColumns(columns, { term, abnormal, runs })[0].entries.map(({ card }) => card.id)
  expect(ids('', true)).toEqual(['1', '3'])
  expect(ids('pay-2', false)).toEqual(['2'])
  expect(ids('feat/4', false)).toEqual(['4'])
  expect(ids('feat', true)).toEqual(['1', '3'])
  expect(columns[0].entries).toHaveLength(4)
})
