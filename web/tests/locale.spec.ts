import { expect, test, type Page } from '@playwright/test'
import { commerce, fixtureResponse, staff } from './control-center-pages-fixture'
import { base as board, mockApi, signIn } from './fixtures'

const base = process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky/' : '/'

async function signedIn(page: Page) {
  await page.route('**/api/v1/**', route => route.fulfill(fixtureResponse(new URL(route.request().url()))))
}

/** 介面不應出現的中文。allowed 是測試資料，介面照原文顯示。 */
function leftovers(page: Page, allowed: string[] = []) {
  return page.evaluate(allowed => {
    const found = [document.title]
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT)
    while (walker.nextNode()) {
      if (!/^(SCRIPT|STYLE)$/.test(walker.currentNode.parentElement!.tagName)) found.push(walker.currentNode.nodeValue!)
    }
    for (const element of document.querySelectorAll('*')) {
      for (const name of ['aria-label', 'title', 'alt', 'placeholder']) found.push(element.getAttribute(name) ?? '')
    }
    return [...new Set(found.map(text => allowed.reduce((rest, data) => rest.replaceAll(data, ''), text).trim()))]
      .filter(text => /[\p{Script=Han}\u3000-\u303f\uff01-\uff5e]/u.test(text))
  }, ['繁體中文', ...allowed])
}

test('從更多功能切換語言，選單保持開啟並記住選擇', async ({ page }) => {
  await signedIn(page)
  await page.goto(base)
  await expect(page.locator('html')).toHaveAttribute('lang', 'zh-TW')
  await page.getByRole('button', { name: '更多功能' }).click()
  await page.getByRole('group', { name: '語言' }).getByRole('button', { name: 'English' }).press('Enter')
  const language = page.getByRole('group', { name: 'Language' })
  await expect(language).toBeVisible()
  await expect(language.getByRole('button', { name: 'English' })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('html')).toHaveAttribute('lang', 'en')
  await expect(page).toHaveTitle(`Workspace home · ${commerce.name} · Husky`)
  await expect(page.getByRole('heading', { name: 'Environment overview' })).toBeVisible()

  await page.reload()
  await expect(page.getByRole('heading', { name: 'Environment overview' })).toBeVisible()
  await page.getByRole('button', { name: 'More', exact: true }).click()
  await language.getByRole('button', { name: '繁體中文' }).click()
  await expect(page.getByRole('heading', { name: '環境部署總覽' })).toBeVisible()
})

test('登入頁切換語言時保留輸入，已顯示的錯誤一併更新', async ({ page }) => {
  await page.route('**/api/v1/session', route => route.fulfill({ status: 401, json: { code: 'unauthenticated' } }))
  await page.route('**/auth/login', route => route.fulfill({ status: 401, json: { code: 'invalid_credentials' } }))
  await page.goto(base)
  await page.getByLabel('企業帳號').fill('synthetic.user')
  await page.getByLabel('密碼').fill('synthetic')
  await page.getByRole('button', { name: '登入' }).click()
  await expect(page.getByText('企業帳號或密碼錯誤，請重新輸入。')).toBeVisible()
  await page.getByRole('button', { name: '顯示設定' }).click()
  await page.getByRole('button', { name: 'English' }).click()
  await expect(page.getByRole('group', { name: 'Language' })).toBeVisible()
  await expect(page.getByText('Incorrect account or password. Try again.')).toBeVisible()
  await expect(page.getByLabel('Company account')).toHaveValue('synthetic.user')
  await expect(page).toHaveTitle('Sign in to workspace · Husky')
  expect(await leftovers(page)).toEqual([])
})

test('網址可固定語言且不覆寫偏好', async ({ page }) => {
  await signedIn(page)
  await page.goto(`${base}?lang=en`)
  await expect(page.getByRole('heading', { name: 'Environment overview' })).toBeVisible()
  expect(await page.evaluate(() => localStorage.getItem('dogstack.locale'))).toBeNull()
})

test('英文介面逐頁沒有殘留中文', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('dogstack.locale', 'en'))
  await signedIn(page)
  const workspace = `${base}workspaces/${commerce.id}`
  for (const path of ['', '/tickets', '/tickets/COM-248', '/gitlab', '/boards/new', '/deployment-templates',
    '/plugins/templates', '/plugins/images', '/plugins/usage', '/plugins/credentials',
    ...['', '/environments', '/runs', '/archives', '/rollbacks', '/events', '/settings', '/lines/settings', '/plugins/flows', '/plugins/runs']
      .map(section => `/boards/${staff.id}${section}`)]) {
    await page.goto(workspace + path)
    await expect(page.locator('main').first()).toBeVisible()
    await expect(page.locator('.loading')).toHaveCount(0)
    expect(await leftovers(page, [commerce.name, '身分平台', '空工作區', '測試使用者', '會員資料同步']), path).toEqual([])
  }
})

test('切換語言時看板上的卡片同步更新，不重新讀取資料', async ({ page }) => {
  await mockApi(page)
  await signIn(page, base.slice(0, -1) + board)
  let requests = 0
  page.on('request', request => { if (request.url().includes('/api/v1/')) requests++ })
  await expect(page.locator('.work-card').first()).toBeVisible()
  await page.getByLabel('搜尋單號或分支').fill('PAY')
  await page.waitForLoadState('networkidle')
  requests = 0
  await page.evaluate(() => window.dogstackLocale!.set('en'))
  await expect(page.getByLabel('Search ticket or branch')).toHaveValue('PAY')
  await expect(page.locator('.work-card [data-move-card]').first()).toHaveAccessibleName(/^Move /)
  expect(requests).toBe(0)
})
