import { expect, test } from 'vitest'
import { ApiError } from '../src/api'
import { snapshotIssue, ticketIndexQuery } from '../src/controlCenterQueries'
import { queries } from '../src/queries'
import { isFormalTarget } from '../src/targetCI'

const poll = (options: { refetchInterval?: unknown }, data?: unknown, error: Error | null = null) =>
  (options.refetchInterval as (query: unknown) => number | false)({ state: { data, error } })

test('輪詢在終止狀態或失去存取權時停止', () => {
  const run = queries.run('w', 'b', 'r')
  expect(poll(run)).toBe(5000)
  expect(poll(run, { status: 'deploying' })).toBe(5000)
  for (const status of ['succeeded', 'superseded', 'blocked', 'failed']) expect(poll(run, { status })).toBe(false)
  const board = queries.board('w', 'b')
  expect(poll(board, {}, new ApiError(404, '找不到'))).toBe(false)
  expect(poll(board, {}, new ApiError(503, '暫時無法連線'))).toBe(5000)
  const policy = queries.governancePolicy('w', 'b')
  expect(poll(policy, {})).toBe(false)
  expect(poll(policy, { rollbackHold: {} })).toBe(5000)
  const publish = queries.publish('w', 'b', 'p')
  expect(poll(publish, { status: 'publishing' })).toBe(5000)
  expect(poll(publish, { status: 'succeeded' })).toBe(false)
  const rollbacks = queries.rollbacks('w', 'b')
  expect(poll(rollbacks, { items: [{ status: 'failed' }, { status: 'unknown' }] })).toBe(5000)
  expect(poll(rollbacks, { items: [{ status: 'succeeded' }] })).toBe(false)
})

test('快照失效各有復原說明，其他錯誤不攔截', () => {
  const issue = (code: string) => snapshotIssue(new ApiError(409, '衝突', code))
  expect(issue('snapshot_scope_changed')).toContain('範圍已變更')
  expect(issue('snapshot_expired')).toContain('已到期')
  expect(issue('invalid_cursor')).toBe(issue('invalid_snapshot'))
  expect(issue('evidence_unavailable')).toBeUndefined()
  expect(snapshotIssue(new Error('網路'))).toBeUndefined()
})

test('主單續頁沿用同一份快照', () => {
  const next = ticketIndexQuery('w', false).getNextPageParam as (page: unknown) => unknown
  expect(next({ snapshotId: 's', nextCursor: 'c' })).toEqual({ snapshotId: 's', cursor: 'c' })
  expect(next({ snapshotId: 's' })).toBeUndefined()
})

test('正式環境依實體環境或 release 階段判定', () => {
  const topology = { targets: [], lines: [{ id: 'default', name: '', stages: [
    { id: 'sit', name: '', kind: 'deploy' as const, targetId: 'sit' },
    { id: 'release', name: '', kind: 'release' as const, targetId: 'prod' },
  ] }] }
  expect(isFormalTarget(topology, 'prod', 'x')).toBe(true)
  expect(isFormalTarget(topology, 'sit', 'live', 'live')).toBe(true)
  expect(isFormalTarget(topology, 'sit', '', '')).toBe(false)
  expect(isFormalTarget(topology, 'sit', 'sit', 'live')).toBe(false)
})
