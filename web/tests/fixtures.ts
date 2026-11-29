import { readFileSync } from 'node:fs'
import type { Page, Route } from '@playwright/test'
import type { Board, MoveCard, Run } from '../src/contracts'

function fixture<T>(name: string): T {
  return JSON.parse(readFileSync(new URL(`../../docs/api/${name}.json`, import.meta.url), 'utf8')) as T
}

export const deploying = fixture<Board>('board-uat-deploying')
export const unknown = fixture<Board>('board-uat-unknown')
export const conflictRun = fixture<Run>('run-conflict')
export const conflictedMove = fixture<MoveCard>('move-card')
export const revisionConflict = fixture<{ code: string; currentRevision: number }>('revision-conflict')
export const base = '/workspaces/commerce/boards/payments'

type Endpoint = (route: Route) => Promise<void>

export async function mockApi(page: Page, handlers: Record<string, Endpoint> = {}) {
  await page.route('**/api/v1/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname.slice('/api/v1'.length)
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
      '/boards/payments': deploying,
      '/boards/payments/runs': [conflictRun],
      '/runs/2': conflictRun,
      '/boards/payments/archives': [],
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
