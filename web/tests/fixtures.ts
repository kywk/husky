import { readFileSync } from 'node:fs'
import type { Page, Route } from '@playwright/test'
import type { Board, BoardRunSummary, Run } from '../src/contracts'
import type { DeploymentLines } from '../src/deploymentLineContracts'

function fixture<T>(name: string): T {
  return JSON.parse(readFileSync(new URL(`../../docs/api/${name}.json`, import.meta.url), 'utf8')) as T
}

export const deploying = fixture<Board>('board-uat-deploying')
export const unknown = fixture<Board>('board-uat-unknown')
export const conflictRun = fixture<Run>('run-conflict')
export const runSummary: BoardRunSummary = {
  boardId: conflictRun.boardId,
  lists: [{
    id: conflictRun.id, listId: conflictRun.listId, status: conflictRun.status,
    steps: conflictRun.steps.flatMap(({ cardId, inputSha, status }) => cardId ? [{ cardId, inputSha, status }] : []),
  }],
}
export const revisionConflict = fixture<{ code: string; currentRevision: number }>('revision-conflict')
export const base = '/workspaces/commerce/boards/payments'

export function lineView(board = deploying, revision = 4): DeploymentLines {
  return {
    boardId: board.id, revision, configRevision: 1, localListId: 'local',
    lines: [{ id: 'default', name: '預設', stages: [
      { id: 'dev', name: 'DEV', kind: 'deploy', targetId: 'dev', upstreamTargetId: 'sit' },
      { id: 'sit', name: 'SIT', kind: 'deploy', targetId: 'sit', upstreamTargetId: 'uat' },
      { id: 'uat', name: 'UAT', kind: 'deploy', targetId: 'uat' },
      { id: 'release', name: '正式發版', kind: 'release' },
    ] }],
    targets: ['dev', 'sit', 'uat'].map((id) => ({ id, name: id.toUpperCase(), environment: id.toUpperCase() })),
    releaseBatches: board.lists.flatMap((list, position) => list.releaseKey
      ? [{ id: list.id, releaseKey: list.releaseKey, position }] : []),
    assignments: board.lists.filter(({ kind }) => kind !== 'local').flatMap((list) => list.cards.map((card, position) => ({
      id: `assignment-${card.id}`, cardId: card.id, lineId: 'default',
      stageId: list.kind === 'release' ? 'uat' : list.kind, releaseListId: list.releaseKey ? list.id : undefined, position,
    }))),
  }
}

type Endpoint = (route: Route) => Promise<void>

export async function mockApi(page: Page, handlers: Record<string, Endpoint> = {}) {
  await page.route('**/api/v1/**', async (route) => {
    const request = route.request()
    const pathname = new URL(request.url()).pathname
    const path = pathname.slice(pathname.indexOf('/api/v1/') + '/api/v1'.length)
    if (path === '/session') {
      await route.fulfill({ status: 404, json: { code: 'auth_not_enabled' } })
      return
    }
    if (request.headers().authorization !== 'Bearer browser-test-token') {
      await route.fulfill({ status: 401, json: { code: 'unauthorized' } })
      return
    }
    const handler = handlers[`${request.method()} ${path}`]
    if (handler) {
      await handler(route)
      return
    }
    const defaults: Record<string, unknown> = {
      '/workspaces': [{ id: 'commerce', name: '商務平台' }, { id: 'ops', name: '維運平台' }],
      '/workspaces/commerce/boards': [{
        id: deploying.id, workspaceId: deploying.workspaceId, repository: deploying.repository,
      }],
      '/workspaces/ops/boards': [],
      '/workspaces/commerce/freezes': { items: [] },
      '/boards/payments': deploying,
      '/boards/payments/sync': { lastSuccessfulScanAt: '2026-12-02T00:00:00Z' },
      '/boards/payments/lines': lineView(),
      '/boards/payments/runs/summary': runSummary,
      '/boards/payments/environments/UAT/run-failure': { boardId: deploying.id, environment: 'UAT' },
      '/boards/payments/deployment-lines/runs/2': conflictRun,
      '/boards/payments/archives/page': { items: [] },
      '/boards/payments/governance': {
        boardId: deploying.id, revision: 1, requireSecondApprover: false, secondApproverForced: false,
      },
    }
    const json = request.method() === 'GET' ? defaults[path] : undefined
    await route.fulfill(json === undefined
      ? { status: 404, json: { code: 'not_found' } }
      : { json })
  })
}

export async function signIn(page: Page, path = base) {
  await page.goto(path)
  await page.getByLabel('開發管理員 Token').fill('browser-test-token')
  await page.getByRole('button', { name: '登入', exact: true }).click()
}

export async function signInLdap(page: Page) {
  await page.getByLabel('企業帳號').fill('alice')
  await page.getByLabel('密碼').fill(' fixture password ')
  await page.getByRole('button', { name: '登入', exact: true }).click()
}
