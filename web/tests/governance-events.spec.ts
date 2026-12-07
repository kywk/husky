import { expect, test } from '@playwright/test'
import type { GovernanceEventPage } from '../src/governanceContracts'
import { base, mockApi, signIn } from './fixtures'

const at = '2026-12-01T08:00:00Z'

test('看板操作紀錄顯示操作者、動作與原因並可翻頁', async ({ page }) => {
  const pages = new Map<string | null, GovernanceEventPage>([
    [null, { nextCursor: 'older', items: [
      { id: '2', at, actorId: 'development-admin', actorName: '', action: 'gitlab.connection_saved', subjectId: 'c', workspaceWide: true,
        detail: { baseUrl: 'https://gitlab.example.test', authentication: 'token', tokenReplaced: true } },
      { id: '1', at, actorId: 'user-1', actorName: '王小明', action: 'release.approved', subjectId: 'a', detail: { releaseKey: 'r1' } },
    ] }],
    ['older', { items: [
      { id: '0', at, actorId: 'user-1', actorName: '王小明', action: 'future.action', subjectId: 'x', detail: { reason: '修正付款失敗' } },
    ] }],
  ])
  await mockApi(page, {
    'GET /boards/payments/governance/events': (route) => route.fulfill({
      json: pages.get(new URL(route.request().url()).searchParams.get('cursor')),
    }),
  })
  await signIn(page, `${base}/governance`)

  const rows = page.getByRole('region', { name: '操作紀錄' }).locator('tbody tr')
  await expect(rows).toHaveCount(2)
  await expect(rows.first()).toContainText('開發管理員')
  await expect(rows.first()).toContainText('整個工作區')
  await expect(rows.first()).toContainText('Access Token（已更換權杖）')
  await expect(rows.nth(1)).toContainText('王小明')
  await expect(rows.nth(1)).toContainText('核准驗收')
  await expect(rows.nth(1)).toContainText('release/r1')
  await page.getByRole('link', { name: '下一頁', exact: true }).click()
  await expect(rows).toContainText(['原因：修正付款失敗'])
  await expect(rows).toContainText(['future.action'])
  await page.getByRole('link', { name: '回到最新紀錄' }).click()
  await expect(rows).toHaveCount(2)
})

test('沒有操作紀錄時顯示空狀態，並可由看板分頁進入', async ({ page }) => {
  await mockApi(page, {
    'GET /boards/payments/governance/events': (route) => route.fulfill({ json: { items: [] } }),
  })
  await signIn(page)
  await page.getByRole('navigation', { name: '服務看板功能' }).getByRole('link', { name: '操作紀錄' }).click()
  await expect(page.getByRole('heading', { name: '尚無操作紀錄' })).toBeVisible()
})
