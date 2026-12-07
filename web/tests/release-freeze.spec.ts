import { expect, test } from '@playwright/test'
import type { Freeze } from '../src/governanceContracts'
import { base, deploying as fixtureBoard, mockApi, signIn } from './fixtures'

const freeze: Freeze = {
  id: 'freeze-1', startsAt: '2026-01-01T00:00:00Z', endsAt: '2099-01-02T00:00:00Z', reason: '年終結帳',
  createdBy: 'development-admin', createdAt: '2026-01-01T00:00:00Z',
}

test('接入設定可建立與取消凍結期', async ({ page }) => {
  let items: Freeze[] = []
  let created: unknown
  let cancelled: unknown
  await mockApi(page, {
    'GET /workspaces/commerce/freezes': (route) => route.fulfill({ json: { items } }),
    'POST /workspaces/commerce/freezes': (route) => {
      created = route.request().postDataJSON()
      items = [freeze]
      return route.fulfill({ status: 201, json: freeze })
    },
    'POST /workspaces/commerce/freezes/freeze-1/cancel': (route) => {
      cancelled = route.request().postDataJSON()
      items = []
      return route.fulfill({ json: freeze })
    },
  })
  await signIn(page, `${base}/settings`)

  await page.getByLabel('適用範圍').selectOption('workspace')
  await page.getByLabel('開始時間').fill('2099-01-01T09:00')
  await page.getByLabel('結束時間').fill('2099-01-02T09:00')
  await page.getByLabel('凍結原因').fill('年終結帳')
  await page.getByRole('button', { name: '建立凍結期' }).click()
  await expect(page.getByText('已建立凍結期。')).toBeVisible()
  await expect(page.getByText('原因：年終結帳')).toBeVisible()
  expect(created).toMatchObject({ reason: '年終結帳' })
  expect(created).not.toHaveProperty('boardId')

  await page.getByRole('button', { name: '取消凍結期' }).click()
  await page.getByLabel('取消原因').fill('提早解除')
  await page.getByRole('button', { name: '確認取消' }).click()
  await expect(page.getByText('目前沒有進行中或未來的凍結期。')).toBeVisible()
  expect(cancelled).toEqual({ reason: '提早解除' })
})

test('發版頁可標 Hotfix，凍結期須填理由覆寫', async ({ page }) => {
  const current = structuredClone(fixtureBoard)
  const release = current.lists.find((list) => list.kind === 'release')!
  const candidate = { runId: 'run-1', artifactId: 'sha256:abc', sha: 'a'.repeat(40) }
  let saved: unknown
  let published: unknown
  await mockApi(page, {
    'GET /boards/payments': (route) => route.fulfill({ json: current }),
    'GET /boards/payments/governance': (route) => route.fulfill({ json: {
      boardId: 'payments', revision: 1, requireSecondApprover: false, secondApproverForced: false, activeFreeze: freeze,
    } }),
    [`GET /releases/${release.id}/legacy-candidates`]: (route) =>
      route.fulfill({ json: {
        boardId: current.id, releaseListId: release.id, listRevision: release.revision, candidates: [candidate],
      } }),
    [`PUT /releases/${release.id}/priority`]: (route) => {
      saved = route.request().postDataJSON()
      release.priority = 'hotfix'
      current.revision += 1
      return route.fulfill({ json: current })
    },
    [`POST /releases/${release.id}/publish`]: (route) => {
      published = route.request().postDataJSON()
      return route.fulfill({ status: 409, json: { code: 'second_approver_required', message: '請由另一位成員發版。' } })
    },
  })
  const expectedRevision = current.revision
  await signIn(page, `${base}/releases/${release.id}`)

  await page.getByRole('button', { name: '標為 Hotfix' }).click()
  await expect(page.getByRole('button', { name: '取消 Hotfix' })).toBeVisible()
  expect(saved).toEqual({ expectedRevision, priority: 'hotfix' })

  await page.getByRole('button', { name: '申請正式發版' }).click()
  const confirm = page.getByRole('button', { name: '確認正式發版' })
  await expect(confirm).toBeDisabled()
  await page.getByLabel('覆寫凍結期理由').fill('正式環境付款失敗')
  await confirm.click()
  await expect(page.getByText('請由另一位成員發版。')).toBeVisible()
  expect(published).toMatchObject({ freezeOverride: { reason: '正式環境付款失敗' } })
})
