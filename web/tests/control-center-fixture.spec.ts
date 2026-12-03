import assert from 'node:assert/strict'
import { expect, test } from '@playwright/test'
import { loadControlCenterCC01 } from './control-center-fixture'

const fixture = loadControlCenterCC01()
const { overview, progress, isolation } = fixture.expected

function boardsIn(workspaceId: string) {
  return fixture.workspaces.find(({ id }) => id === workspaceId)?.boards ?? []
}

function boardIn(workspaceId: string, boardId: string) {
  return boardsIn(workspaceId).find((board) => board.id === boardId && board.workspaceId === workspaceId)
}

test('CC-AC02 單格顯示六張主單、前五筆及同快照續頁', () => {
  const cell = overview.sixTicketCell
  const board = boardIn(cell.workspaceId, cell.boardId)
  const target = board?.targets.find(({ id }) => id === cell.targetId)
  assert.ok(board && target?.current)
  const current = target.current
  const ticketKeys = [...new Set(current.cardIds.map((id) => {
    const card = board.cards.find((card) => card.id === id)
    assert.ok(card, `Missing card ${id} on board ${board.id}`)
    return card.ticketKey
  }))]
  expect(current.cardIds).toHaveLength(7)
  expect(cell).toMatchObject({ state: 'confirmed', snapshotRunId: current.runId, total: 6, preview: ticketKeys.slice(0, 5) })
  expect(cell.preview).toHaveLength(5)
  expect(cell.pages).toHaveLength(2)
  const [first, second] = cell.pages
  expect(first).toMatchObject({ snapshotRunId: current.runId, cursor: null, items: cell.preview })
  expect(first.nextCursor).toBeTruthy()
  expect(second).toMatchObject({ snapshotRunId: current.runId, cursor: first.nextCursor, nextCursor: null, items: ['COM-243'] })
  expect(cell.pages.flatMap(({ items }) => items)).toEqual(ticketKeys)

  const warning = overview.warning
  expect(warning).toMatchObject({ workspaceId: cell.workspaceId, boardId: cell.boardId, targetId: cell.targetId })
  expect(target.latestRun).toMatchObject({ id: warning.runId, status: 'blocked' })
  expect(warning.runId).not.toBe(current.runId)
  expect(target.latestRun?.steps).toContainEqual(expect.objectContaining({ kind: 'card', cardId: warning.cardId, status: 'conflict' }))
  expect(board.cards).toContainEqual(expect.objectContaining({ id: warning.cardId }))
})

test('CC-AC02 狀態未知保留最近成功，LOCAL 只有尚未部署的主單', () => {
  const cell = overview.unknownCell
  const board = boardIn(cell.workspaceId, cell.boardId)
  const target = board?.targets.find(({ id }) => id === cell.targetId)
  assert.ok(board && target?.lastSuccessful)
  expect(cell).toMatchObject({ state: 'unknown', snapshotRunId: null, total: null, preview: [] })
  expect(target).toMatchObject({ state: 'unknown', current: null, environment: 'staging/canary' })
  const success = target.lastSuccessful
  expect(success.runId).toBe(cell.lastSuccessfulRunId)
  expect(success.environment).toBe(target.environment)
  expect(success.pipeline.url).toContain(`/${board.repository.path}/-/pipelines/`)
  expect(Number.isFinite(Date.parse(success.deployedAt))).toBe(true)
  expect(target.latestRun?.id).not.toBe(success.runId)
  expect(overview.localCell).toMatchObject({ workspaceId: cell.workspaceId, boardId: cell.boardId, total: 1, preview: ['COM-241'] })
  for (const id of success.cardIds) {
    const card = board.cards.find((card) => card.id === id)
    assert.ok(card)
    expect(overview.localCell.preview).not.toContain(card.ticketKey)
  }
})

test('CC-AC03 COM-248 在同一列顯示三個服務並保留各分支', () => {
  const rows = progress.filter(({ workspaceId }) => workspaceId === 'commerce')
  const com248 = rows.filter(({ ticketKey }) => ticketKey === 'COM-248')
  expect(com248).toHaveLength(1)
  const placements = com248[0].services.map((service) => {
    const board = boardIn('commerce', service.boardId)
    const target = board?.targets.find(({ id }) => id === service.targetId)
    assert.ok(board && target?.current)
    expect(target.environment).toBe(service.environment)
    const branches = service.cardIds.map((id) => {
      expect(target.current?.cardIds).toContain(id)
      const card = board.cards.find((card) => card.id === id)
      assert.ok(card)
      expect(card.ticketKey).toBe('COM-248')
      return card.branchRef
    })
    return { name: board.name, environment: service.environment, branches }
  })
  expect(placements).toEqual([
    { name: 'CMS', environment: 'SIT', branches: ['refs/heads/ticket/COM-248-api'] },
    { name: 'Staff', environment: 'DEV', branches: ['refs/heads/ticket/COM-248-api', 'refs/heads/ticket/COM-248-ui'] },
    { name: 'CRM', environment: 'DEV', branches: ['refs/heads/ticket/COM-248-api'] },
  ])
  expect(rows.filter(({ different }) => different).map(({ ticketKey }) => ticketKey)).toEqual(['COM-248'])
})

test('跨工作區分別讀取同名 CMS、同主單與部署快照', () => {
  const { workspaceId, boardId, foreignWorkspaceId, foreignBoardId, targetId, foreignSnapshotRunId, ticketKey } = isolation
  const local = boardIn(workspaceId, boardId)
  const foreign = boardIn(foreignWorkspaceId, foreignBoardId)
  assert.ok(local && foreign)
  expect(boardsIn(workspaceId).map(({ id }) => id)).toEqual(isolation.visibleBoardIds)
  expect(local.name).toBe('CMS')
  expect(foreign.name).toBe(local.name)
  expect(foreign.repository.projectId).not.toBe(local.repository.projectId)
  expect(boardIn(workspaceId, foreignBoardId)).toBeUndefined()
  expect(boardIn(foreignWorkspaceId, boardId)).toBeUndefined()
  expect(local.targets.find(({ id }) => id === targetId)?.current?.runId).not.toBe(foreignSnapshotRunId)
  expect(foreign.targets.find(({ id }) => id === targetId)?.current?.runId).toBe(foreignSnapshotRunId)

  const foreignRows = progress.filter((row) => row.workspaceId === foreignWorkspaceId && row.ticketKey === ticketKey)
  expect(foreignRows).toHaveLength(1)
  expect(foreignRows[0].services.map(({ boardId }) => boardId)).toEqual([foreignBoardId])
  expect(progress.filter((row) => row.workspaceId === workspaceId && row.ticketKey === ticketKey)
    .flatMap(({ services }) => services.map(({ boardId }) => boardId))).not.toContain(foreignBoardId)
})
