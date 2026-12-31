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
    ...['', '/environments', '/runs', '/archives', '/archives/rollback', '/governance', '/settings', '/lines/settings', '/plugins/flows', '/plugins/runs']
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

test('英文介面以代碼翻譯後端的句子，沒有代碼時顯示原文', async ({ page }) => {
  const at = '2026-12-02T00:00:00Z'
  const item = {
    id: 'rollback-1', boardId: 'payments', releaseKey: 'r1', archiveId: 'archive-1', sha: 'a'.repeat(40), artifactId: 'artifact-1',
    targetEnvironment: 'production', status: 'failed', retryable: true, requestedBy: 'alice', requestedAt: at,
    reason: '退版部署失敗，請處理 pipeline 問題後重試。', reasonCode: 'rollback_failed',
  }
  await mockApi(page, {
    'GET /boards/payments/rollbacks': route => route.fulfill({ json: { items: [
      item, { ...item, id: 'rollback-0', retryable: false, reason: '升級前的說明', reasonCode: undefined },
    ] } }),
    'GET /boards/payments/rollback-versions': route => route.fulfill({ json: { enabled: true, targets: [], items: [] } }),
    'POST /boards/payments/rollbacks/rollback-1/retry': route => route.fulfill({ status: 409, json: {
      code: 'invalid_request', reason: 'success_branch_overlap', message: '中文句',
      params: { target: 'sit', branch: 'a', otherTarget: 'uat', otherBranch: 'a/b' },
    } }),
  })
  await signIn(page, `${base.slice(0, -1)}${board}/archives/rollback`)
  await expect(page.getByText(item.reason)).toBeVisible()
  await page.evaluate(() => window.dogstackLocale!.set('en'))
  await expect(page.getByText('Rollback deployment failed. Fix the pipeline problem, then retry.')).toBeVisible()
  await expect(page.getByText('升級前的說明')).toBeVisible()
  await page.getByRole('button', { name: 'Retry rollback' }).click()
  await page.getByRole('button', { name: 'Confirm retry' }).click()
  await expect(page.getByText('The successful deployment branch “a” of target “sit” conflicts with branch “a/b” of “uat”.', { exact: false })).toBeVisible()
})

test('語言包下載失敗時保留目前語言，可以重試', async ({ page }) => {
  await signedIn(page)
  let blocked = true
  await page.route('**/locales/en/**', route => blocked ? route.abort() : route.continue())
  await page.goto(base)
  await page.getByRole('button', { name: '更多功能' }).click()
  await page.getByRole('button', { name: 'English' }).click()
  const notice = page.getByRole('alert').filter({ hasText: '語言載入失敗' })
  await expect(notice).toBeVisible()
  await expect(page.getByRole('heading', { name: '環境部署總覽' })).toBeVisible()
  blocked = false
  await notice.getByRole('button', { name: '重試' }).click()
  await expect(page.getByRole('heading', { name: 'Environment overview' })).toBeVisible()
  await expect(notice).toHaveCount(0)
})

test('只下載目前語言，已選語言在畫面出現前就緒', async ({ page }) => {
  await signedIn(page)
  const packs: string[] = []
  page.on('request', request => { if (/\/locales\/en\//.test(request.url())) packs.push(request.url()) })
  await page.goto(base)
  await expect(page.getByRole('heading', { name: '環境部署總覽' })).toBeVisible()
  expect(packs).toEqual([])
  await page.addInitScript(() => {
    localStorage.setItem('dogstack.locale', 'en')
    new MutationObserver(() => {
      if (/\p{Script=Han}/u.test(document.getElementById('root')?.querySelector('h1, h2')?.textContent ?? '')) document.documentElement.dataset.flash = 'true'
    }).observe(document, { childList: true, subtree: true })
  })
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Environment overview' })).toBeVisible()
  expect(packs.length).toBeGreaterThan(0)
  await expect(page.locator('html')).not.toHaveAttribute('data-flash')
})
