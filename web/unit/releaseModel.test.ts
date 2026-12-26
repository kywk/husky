import { describe, expect, it } from 'vitest'
import type { Board, BoardList, ConfiguredReleaseCandidates, LegacyReleaseCandidates, PublishJob } from '../src/contracts'
import { isValidOperation, releaseCandidates } from '../src/releaseModel'

const a = { runId: 'run-a', artifactId: 'artifact-a', sha: 'a' }
const b = { runId: 'run-b', artifactId: 'artifact-b', sha: 'b' }
const scope = { lineId: 'main', stageId: 'uat', releaseStageId: 'release' }
const uat = (state: string, listId: string) => ({ environments: { UAT: { state, current: { ...a, listId } } } }) as unknown as Board
const list = (extra: Partial<BoardList> = {}) => ({ id: 'release-1', kind: 'release', revision: 3, cards: [], ...extra }) as BoardList
const configured = (stageId = 'uat') => ({ boardId: 'board', releaseListId: 'release-1', current: a, candidates: [a, b],
  batch: { ...scope, stageId, configRevision: 1, targetId: 'target', verificationEnvironment: 'staging' } }) as ConfiguredReleaseCandidates
const legacy = (listRevision: number) => ({ boardId: 'board', releaseListId: 'release-1', listRevision, candidates: [b] }) as LegacyReleaseCandidates

describe('releaseCandidates', () => {
  it('綁定部署線的批次只採用相同階段的候選', () => {
    const input = { board: uat('confirmed', 'release-1'), releaseId: 'release-1', release: list({ releaseScope: scope }) }
    expect(releaseCandidates({ ...input, configured: configured() }))
      .toEqual({ scoped: true, confirmed: true, verification: 'staging', current: a, available: [a, b] })
    for (const other of [configured('sit'), undefined]) {
      expect(releaseCandidates({ ...input, configured: other }))
        .toEqual({ scoped: true, confirmed: false, verification: '驗收環境', current: undefined, available: [] })
    }
  })

  it('未綁定的批次只採用已確認的 UAT 與相同修訂版的候選', () => {
    const input = { releaseId: 'release-1', release: list() }
    expect(releaseCandidates({ ...input, board: uat('confirmed', 'release-1'), legacy: legacy(3) }))
      .toMatchObject({ scoped: false, verification: 'UAT', current: a, available: [b] })
    expect(releaseCandidates({ ...input, board: uat('confirmed', 'release-2'), legacy: legacy(2) }))
      .toMatchObject({ current: undefined, available: [] })
    expect(releaseCandidates({ ...input, board: uat('unknown', 'release-1') }).current).toBeUndefined()
  })
})

describe('isValidOperation', () => {
  const job = (status: string, abandonable = false) => ({ ...a, status, abandonable }) as unknown as PublishJob
  const state = { current: a, candidates: [a], mayStart: true }

  it('對象已更新時不可送出', () => {
    expect(isValidOperation({ kind: 'approve', candidate: a }, state)).toBe(true)
    expect(isValidOperation({ kind: 'approve', candidate: b }, state)).toBe(false)
    expect(isValidOperation({ kind: 'publish', candidate: a }, state)).toBe(true)
    expect(isValidOperation({ kind: 'publish', candidate: b }, state)).toBe(false)
    expect(isValidOperation({ kind: 'publish', candidate: a }, { ...state, mayStart: false })).toBe(false)
  })

  it('續作與放棄依發版工作狀態判斷', () => {
    expect(isValidOperation({ kind: 'resume', candidate: a }, { ...state, work: job('retryable') })).toBe(true)
    expect(isValidOperation({ kind: 'resume', candidate: a }, { ...state, work: job('publishing') })).toBe(false)
    expect(isValidOperation({ kind: 'abandon', candidate: a }, { ...state, work: job('retryable', true) })).toBe(true)
    expect(isValidOperation({ kind: 'abandon', candidate: a }, state)).toBe(false)
  })
})
