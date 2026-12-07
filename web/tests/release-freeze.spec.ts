import { expect, test } from '@playwright/test'
import type { Freeze } from '../src/governanceContracts'
import { base, mockApi, signIn } from './fixtures'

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
