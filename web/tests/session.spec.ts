import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import { base, deploying, lineView, runSummary } from './fixtures'

const prefix = process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky' : ''
const deepLink = prefix + base + '?view=uat#candidate'
const csrfToken = 'session-bound-fixture'

async function mockNamedSession(page: Page, initiallySignedIn = false) {
  let signedIn = initiallySignedIn
  let workspaceCreated = false
  let businessRequests = 0
  let logoutRequests = 0
  let writeRequests = 0

  await page.route((url) => url.pathname === prefix + '/auth/login', async (route) => {
    const url = new URL(route.request().url())
    expect(url.searchParams.get('returnTo')).toBe(deepLink)
    signedIn = true
    await route.fulfill({ status: 303, headers: { Location: deepLink } })
  })
  await page.route((url) => url.pathname === prefix + '/auth/logout', async (route) => {
    const req = route.request()
    expect(req.method()).toBe('POST')
    expect(req.headers()['x-csrf-token']).toBe(csrfToken)
    expect(req.headers().authorization).toBeUndefined()
    logoutRequests++
    signedIn = false
    await route.fulfill({ status: 204 })
  })
  await page.route('**/api/v1/**', async (route) => {
    const req = route.request()
    const path = new URL(req.url()).pathname.slice((prefix + '/api/v1').length)
    expect(req.headers().authorization).toBeUndefined()
    if (path !== '/session') businessRequests++
    if (!signedIn) {
      await route.fulfill({ status: 401, json: { code: 'unauthenticated' } })
      return
    }
    if (req.method() === 'POST' && path === '/workspaces') {
      expect(req.headers()['x-csrf-token']).toBe(csrfToken)
      workspaceCreated = true
      writeRequests++
      await route.fulfill({ status: 201, json: { id: 'new-space', name: '具名工作區' } })
      return
    }
    expect(req.headers()['x-csrf-token']).toBeUndefined()
    const endpoints: Record<string, unknown> = {
      '/session': { user: { id: 'user-a', displayName: '王小明' }, csrfToken, expiresAt: new Date(Date.now() + 60_000).toISOString() },
      '/workspaces': workspaceCreated
        ? [{ id: 'commerce', name: '商務平台' }, { id: 'new-space', name: '具名工作區' }]
        : [{ id: 'commerce', name: '商務平台' }],
      '/workspaces/commerce/boards': [{ id: deploying.id, workspaceId: deploying.workspaceId, repository: deploying.repository }],
      '/workspaces/new-space/boards': [],
      '/boards/payments': deploying,
      '/boards/payments/sync': { lastSuccessfulScanAt: '2026-12-02T00:00:00Z' },
      '/boards/payments/lines': lineView(),
      '/boards/payments/runs/summary': runSummary,
      '/boards/payments/environments/UAT/run-failure': { boardId: deploying.id, environment: 'UAT' },
      '/boards/payments/archives/page': { items: [] },
    }
    await route.fulfill(endpoints[path] !== undefined
      ? { json: endpoints[path] }
      : { status: 404, json: { code: 'not_found' } })
  })

  return {
    expire: () => { signedIn = false },
    counts: () => ({ businessRequests, logoutRequests, writeRequests }),
  }
}

test('具名登入保留看板深層連結、重新整理、CSRF 寫入及登出', async ({ page }) => {
  const mocked = await mockNamedSession(page)
  const account = page.getByRole('group', { name: '登入身分' })
  const login = page.getByRole('link', { name: '使用 SSO 登入' })
  const board = page.getByRole('navigation', { name: '服務看板功能' })

  await page.goto(deepLink)
  await expect(login).toBeVisible()
  await expect(page.getByLabel('開發管理員 Token')).toHaveCount(0)
  expect(mocked.counts().businessRequests).toBe(0)
  await login.click()
  await expect(page).toHaveURL(new URL(deepLink, page.url()).href)
  await expect(board).toBeVisible()
  await page.getByRole('button', { name: '功能選單' }).click()
  await expect(account).toBeVisible()
  await expect(account).toHaveText('王小明')

  await page.reload()
  await expect(board).toBeVisible()
  await page.getByRole('button', { name: '功能選單' }).click()
  await expect(account).toBeVisible()
  await expect(account).toHaveText('王小明')
  await expect(page).toHaveURL(new URL(deepLink, page.url()).href)

  await page.getByRole('button', { name: '新增工作區' }).click()
  await page.getByLabel('工作區名稱').fill('具名工作區')
  await page.getByRole('button', { name: '建立工作區' }).click()
  await expect(page).toHaveURL(new URL(prefix + '/workspaces/new-space', page.url()).href)
  expect(mocked.counts().writeRequests).toBe(1)

  await page.getByRole('button', { name: '功能選單' }).click()
  await page.getByRole('button', { name: '登出', exact: true }).click()
  await expect(login).toBeVisible()
  await expect(account).toHaveCount(0)
  expect(mocked.counts().logoutRequests).toBe(1)
})

test('受保護 API 回 401 時在目前路徑回到登入', async ({ page }) => {
  const mocked = await mockNamedSession(page, true)
  await page.goto(deepLink)
  const archiveLink = page.getByRole('link', { name: '發版封存', exact: true })
  await expect(archiveLink).toBeVisible()

  mocked.expire()
  await archiveLink.click()
  const login = page.getByRole('link', { name: '使用 SSO 登入' })
  await expect(login).toBeVisible()
  await expect(login).toHaveAttribute('href', prefix + '/auth/login?' +
    new URLSearchParams({ returnTo: prefix + base + '/archives' }))
  await expect(page.getByRole('navigation', { name: '服務看板功能' })).toHaveCount(0)
})

test('API 探測異常時顯示重試並保留登入模式判斷', async ({ page }) => {
  let available = false
  await page.route('**/api/v1/session', async (route) => {
    await route.fulfill(available
      ? { status: 401, json: { code: 'unauthenticated' } }
      : { status: 404, json: { code: 'not_found' } })
  })
  await page.goto(deepLink)
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(page.getByLabel('開發管理員 Token')).toHaveCount(0)
  await expect(page.getByRole('link', { name: '使用 SSO 登入' })).toHaveCount(0)
  available = true
  await page.getByRole('button', { name: '重新載入' }).click()
  await expect(page.getByRole('link', { name: '使用 SSO 登入' })).toBeVisible()
})
