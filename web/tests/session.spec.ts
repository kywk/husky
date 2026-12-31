import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import { base, deploying, lineView, mockApi, runSummary, signIn, signInLdap } from './fixtures'

const prefix = process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky' : ''
const deepLink = prefix + base + '?view=uat#candidate'
const csrfToken = 'session-bound-fixture'

async function mockNamedSession(page: Page, initiallySignedIn = false) {
  let signedIn = initiallySignedIn
  let workspaceCreated = false
  let businessRequests = 0
  let logoutRequests = 0
  let writeRequests = 0

  const session = { user: { id: 'user-a', displayName: '王小明' }, csrfToken, expiresAt: new Date(Date.now() + 60_000).toISOString() }

  await page.route((url) => url.pathname === prefix + '/auth/login', async (route) => {
    const req = route.request()
    expect(req.method()).toBe('POST')
    expect(new URL(req.url()).search).toBe('')
    expect(req.headers()['content-type']).toBe('application/json')
    expect(req.headers()['cache-control']).toBe('no-store')
    expect(req.headers().authorization).toBeUndefined()
    expect(req.postDataJSON()).toEqual({ username: 'alice', password: ' fixture password ' })
    signedIn = true
    await route.fulfill({ json: session })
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
      '/session': session,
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
  const login = page.getByLabel('企業帳號')
  const board = page.getByRole('navigation', { name: '服務看板功能' })

  await page.goto(deepLink)
  await expect(login).toBeVisible()
  await expect(page.getByLabel('開發管理員 Token')).toHaveCount(0)
  expect(mocked.counts().businessRequests).toBe(0)
  const documents: string[] = []
  page.on('request', request => {
    if (request.isNavigationRequest()) documents.push(request.url())
  })
  await signInLdap(page)
  await expect(page).toHaveURL(new URL(deepLink, page.url()).href)
  await expect(board).toBeVisible()
  expect(documents).toEqual([])
  await page.getByRole('button', { name: '更多功能' }).click()
  await expect(account).toBeVisible()
  await expect(account).toHaveText('王小明')

  await page.reload()
  await expect(board).toBeVisible()
  await page.getByRole('button', { name: '更多功能' }).click()
  await expect(account).toBeVisible()
  await expect(account).toHaveText('王小明')
  await expect(page).toHaveURL(new URL(deepLink, page.url()).href)

  await page.getByRole('button', { name: '新增工作區' }).click()
  await page.getByLabel('工作區名稱').fill('具名工作區')
  await page.getByRole('button', { name: '建立工作區' }).click()
  await expect(page).toHaveURL(new URL(prefix + '/workspaces/new-space', page.url()).href)
  expect(mocked.counts().writeRequests).toBe(1)

  await page.getByRole('button', { name: '更多功能' }).click()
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

  // 換頁請求送達時才失效，避免背景更新先收到 401 而移除連結。
  let rejected = false
  await page.route('**/archives/page', async (route) => {
    rejected = true
    mocked.expire()
    await route.fallback()
  })
  await archiveLink.click()
  const login = page.getByLabel('企業帳號')
  await expect(login).toBeVisible()
  await expect(page.getByText('登入已失效，請重新登入。')).toBeVisible()
  await expect(page).toHaveURL(new URL(prefix + base + '/archives', page.url()).href)
  await expect(page.getByRole('navigation', { name: '服務看板功能' })).toHaveCount(0)
  expect(rejected).toBe(true)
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
  await expect(page.getByLabel('企業帳號')).toHaveCount(0)
  available = true
  await page.getByRole('button', { name: '重新載入' }).click()
  await expect(page.getByLabel('企業帳號')).toBeVisible()
})

test('企業登入拒絕空密碼，驗證失敗清除密碼並顯示對應提示', async ({ page }) => {
  await mockNamedSession(page)
  const failures = [
    [401, 'invalid_credentials', '企業帳號或密碼錯誤'],
    [403, 'forbidden', '請聯絡管理員確認存取權限'],
    [429, 'rate_limited', '登入嘗試次數過多'],
    [503, 'authentication_unavailable', '企業驗證服務暫時無法使用'],
  ] as const
  let attempts = 0
  await page.route('**/auth/login', async route => {
    const [status, code] = failures[attempts++]
    await route.fulfill({ status, json: { code, message: 'internal detail' },
      headers: status === 429 ? { 'Retry-After': '60' } : {} })
  })
  await page.goto(deepLink)
  const username = page.getByLabel('企業帳號')
  const password = page.getByLabel('密碼')
  const submit = page.getByRole('button', { name: '登入', exact: true })
  await username.fill('alice')
  await submit.click()
  await expect(password).toBeFocused()
  expect(attempts).toBe(0)
  for (const [, , message] of failures) {
    await password.fill('test-only')
    await submit.click()
    await expect(page.getByRole('alert')).toContainText(message)
    await expect(page.getByRole('alert')).not.toContainText('internal detail')
    await expect(password).toHaveValue('')
    await expect(username).toHaveValue('alice')
    await expect(page).toHaveURL(new URL(deepLink, page.url()).href)
  }
})

test('開發模式收到 auth_not_enabled 後使用管理員 Token 登入', async ({ page }) => {
  await mockApi(page)
  await signIn(page, deepLink)
  await expect(page.getByRole('navigation', { name: '服務看板功能' })).toBeVisible()
  await page.getByRole('button', { name: '更多功能' }).click()
  await page.getByRole('button', { name: '登出', exact: true }).click()
  await expect(page.getByLabel('開發管理員 Token')).toBeVisible()
  await expect(page.getByLabel('企業帳號')).toHaveCount(0)
})
