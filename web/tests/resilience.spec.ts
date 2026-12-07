import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import { commerce, fixtureIndex, fixtureOverview, fixtureResponse, staff } from './control-center-pages-fixture'
import type { FixtureResponse } from './control-center-pages-fixture'

const appPath = (path: string) => `${process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky' : ''}${path}`
const workspacePath = appPath(`/workspaces/${commerce.id}`)

async function mockControlCenter(page: Page, override?: (url: URL) => FixtureResponse | undefined) {
  await page.route('**/api/v1/**', (route) => {
    const url = new URL(route.request().url())
    return route.fulfill(override?.(url) ?? fixtureResponse(url))
  })
}

test('分段檔案載入失敗時提示重新載入，導覽仍可用', async ({ page }) => {
  await mockControlCenter(page)
  const chunk = /\/src\/ArchivePage\.tsx/
  await page.route(chunk, (route) => route.abort())
  await page.goto(`${workspacePath}/boards/${staff.id}/archives`)
  const prompt = page.getByRole('alert').filter({ hasText: 'Husky 可能已更新版本' })
  await expect(prompt).toBeVisible()
  await page.getByRole('link', { name: 'Husky 首頁' }).click()
  await expect(page.getByRole('heading', { name: '環境部署總覽' })).toBeVisible()
  await expect(prompt).toHaveCount(0)

  await page.goBack()
  await expect(prompt).toBeVisible()
  await page.unroute(chunk)
  await prompt.getByRole('button', { name: '重新載入頁面' }).click()
  await expect(page.getByRole('navigation', { name: '工作區導覽' })).toBeVisible()
  await expect(prompt).toHaveCount(0)
})

test('頁面元件拋錯時保留導覽，切換頁面後恢復', async ({ page }) => {
  await mockControlCenter(page, (url) => url.pathname.endsWith(`/${commerce.id}/overview`)
    ? { json: { ...fixtureOverview(commerce), totals: null } } : undefined)
  await page.goto(workspacePath)
  const prompt = page.getByRole('alert').filter({ hasText: '這個畫面發生錯誤' })
  await expect(prompt.getByRole('button', { name: '重新載入頁面' })).toBeVisible()
  await page.getByRole('link', { name: '跨服務開發進度' }).click()
  await expect(page.getByRole('region', { name: '跨服務開發進度矩陣' })).toBeVisible()
  await expect(prompt).toHaveCount(0)
})

for (const view of [
  { name: '總覽', path: '', reload: '重新載入總覽' },
  { name: '跨服務進度', path: '/tickets', reload: '重新載入主單' },
]) {
  test(`${view.name}顯示資料時間，超過 5 分鐘提示重新載入`, async ({ page }) => {
    await page.clock.install()
    // 每次讀取回傳當下時間，重新載入後取得新的快照。
    let now = Date.now()
    await mockControlCenter(page, (url) => {
      const asOf = new Date(now).toISOString()
      if (url.pathname.endsWith(`/${commerce.id}/overview`)) return { json: { ...fixtureOverview(commerce), asOf } }
      if (url.pathname.endsWith(`/${commerce.id}/tickets`)) return { json: { ...fixtureIndex(commerce), asOf } }
    })
    await page.goto(workspacePath + view.path)
    await expect(page.locator('.cc-asof time')).toHaveAttribute('datetime', new Date(now).toISOString())
    const stale = page.getByText('資料已超過 5 分鐘', { exact: false })
    await page.clock.fastForward('04:00')
    await expect(stale).toHaveCount(0)
    await page.clock.fastForward('01:30')
    await expect(stale).toContainText(view.reload)
    now = await page.evaluate(() => Date.now())
    await page.getByRole('button', { name: view.reload }).click()
    await expect(page.locator('.cc-asof time')).toHaveAttribute('datetime', new Date(now).toISOString())
    await expect(stale).toHaveCount(0)
  })
}
