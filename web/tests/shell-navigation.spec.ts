import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'
import { loadControlCenterCC01 } from './control-center-fixture'
import { conflictRun, lineView, signInLdap } from './fixtures'

const prefix = process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky' : ''
const apiPrefix = `${prefix}/api/v1`
const { workspaces: [commerce, identity], expected: { isolation } } = loadControlCenterCC01()
const { boards: [cms, staff] } = commerce
const foreignCms = identity.boards.find(({ id }) => id === isolation.foreignBoardId)!
const workspacePath = (id: string) => `/workspaces/${id}`
const boardPath = (workspaceId: string, boardId: string) => `${workspacePath(workspaceId)}/boards/${boardId}`
const cmsPath = boardPath(commerce.id, cms.id)
const foreignPath = boardPath(identity.id, foreignCms.id)
const login = (page: Page) => page.getByLabel('企業帳號')
const drawer = (page: Page) => page.getByRole('button', { name: '開啟導覽' })
const toggle = (page: Page) => page.getByRole('button', { name: '更多功能', exact: true })
const menu = (page: Page) => page.getByRole('navigation', { name: '更多功能', exact: true })
const rail = (page: Page) => page.getByRole('navigation', { name: '工作區導覽' })
const logo = (page: Page) => page.getByRole('link', { name: 'Husky 首頁' })

const members = {
  a: { id: 'cc-user-a', displayName: '具名甲' },
  b: { id: 'cc-user-b', displayName: '具名乙' },
}
type Member = keyof typeof members

async function mockControlCenter(page: Page, member: Member | null = 'a', handlers: Record<string, (route: Route) => Promise<void>> = {}) {
  let signedIn = member
  let nextMember: Member = 'a'
  let available = [commerce, identity]
  let logoutHeader: string | undefined
  const boardRequests: string[] = []
  const expiresAt = new Date(Date.now() + 60_000).toISOString()

  await page.route((url) => url.pathname === `${prefix}/auth/login`, async (route) => {
    signedIn = nextMember
    await route.fulfill({ json: { user: members[signedIn], csrfToken: `csrf-fixture-${signedIn}`, expiresAt } })
  })
  await page.route((url) => url.pathname === `${prefix}/auth/logout`, async (route) => {
    logoutHeader = route.request().headers()['x-csrf-token']
    signedIn = null
    await route.fulfill({ status: 204 })
  })
  await page.route('**/api/v1/**', async (route) => {
    const path = new URL(route.request().url()).pathname.slice(apiPrefix.length)
    if (!signedIn) return route.fulfill({ status: 401, json: { code: 'unauthenticated' } })
    const handler = handlers[`${route.request().method()} ${path}`]
    if (handler) return handler(route)
    const workspaceList = available.map(({ id, name }) => ({ id, name, canManageGitLab: true }))
    const boardList = Object.fromEntries(available.map(({ id, boards }) => [
      `${workspacePath(id)}/boards`, boards.map(({ id, workspaceId, name, repository }) => ({ id, workspaceId, name, repository })),
    ]))
    if (path in boardList) boardRequests.push(path)
    const endpoints: Record<string, unknown> = {
      ...boardList,
      '/session': { user: members[signedIn], csrfToken: `csrf-fixture-${signedIn}`, expiresAt },
      '/workspaces': workspaceList,
      [`/boards/${cms.id}/deployment-lines/runs/${conflictRun.id}`]: { ...conflictRun, boardId: cms.id },
      [`/boards/${cms.id}/lines`]: { ...lineView(), boardId: cms.id },
      [`/boards/${staff.id}/lines`]: { ...lineView(), boardId: staff.id },
    }
    await route.fulfill(path in endpoints ? { json: endpoints[path] } : { status: 404, json: { code: 'not_found' } })
  })

  return {
    next: (member: Member) => { nextMember = member },
    restrictToCommerce: () => { available = [commerce] },
    logoutHeader: () => logoutHeader,
    boardRequests,
  }
}

test('品牌登入在深連結保留子路徑、查詢與錨點，Logo 回目前工作區首頁', async ({ page }) => {
  await mockControlCenter(page, null)
  const deepLink = `${prefix}${cmsPath}/runs/${conflictRun.id}?from=alerts#conflict`
  await page.goto(deepLink)
  await expect(page.getByRole('heading', { name: '登入工作區' })).toBeVisible()
  await expect(page.locator('.brand-login-art')).toBeVisible()
  await expect(page.locator('input[type=password]')).toBeVisible()
  await signInLdap(page)
  await expect(page).toHaveURL(new URL(deepLink, page.url()).href)
  await expect(page.getByRole('heading', { name: cms.name, exact: true })).toBeVisible()
  await expect(page.locator('.workspace-bar')).toContainText(cms.repository.path)
  await expect(page.getByText(conflictRun.steps.find((step) => step.conflictFiles?.length)!.conflictFiles![0])).toBeVisible()

  await logo(page).click()
  await expect(page).toHaveURL(new URL(prefix + workspacePath(commerce.id), page.url()).href)
  await expect(page.getByRole('heading', { name: '環境部署總覽' })).toBeVisible()
  await expect(page.getByRole('main')).toBeFocused()
  await expect(rail(page).getByRole('link', { name: '跨服務開發進度' })).toBeVisible()
  await toggle(page).click()
  await expect(menu(page).getByRole('group', { name: '切換工作區' }).getByRole('link')).toHaveCount(2)
  await expect(menu(page).getByRole('link', { name: commerce.name })).toHaveAttribute('aria-current', 'true')
  await menu(page).getByRole('link', { name: '發佈線設定' }).click()
  await expect(page).toHaveURL(new URL(`${prefix}${cmsPath}/lines/settings`, page.url()).href)
  const services = page.getByRole('combobox', { name: '服務', exact: true })
  await expect(services).toBeVisible()
  expect(await services.evaluate((element) => element.getBoundingClientRect().height)).toBe(40)
  await services.selectOption(staff.id)
  await expect(page).toHaveURL(new URL(`${prefix}${boardPath(commerce.id, staff.id)}/lines/settings`, page.url()).href)
  await expect(services).toHaveValue(staff.id)
})

test('切區取消仍在等待的來源查詢，返回原區時重新讀取資料', async ({ page }) => {
  let release!: () => void
  const delayed = new Promise<void>((resolve) => { release = resolve })
  const ticketPath = `${workspacePath(commerce.id)}/tickets/${isolation.ticketKey}`
  const mocked = await mockControlCenter(page, 'a', {
    [`GET ${ticketPath}`]: async (route) => {
      await delayed
      await route.fulfill({ status: 401, json: { code: 'unauthenticated' } }).catch(() => undefined)
    },
  })
  const requestPath = `${apiPrefix}${ticketPath}`
  const requestStarted = page.waitForRequest((request) => new URL(request.url()).pathname === requestPath)
  await page.goto(prefix + ticketPath)
  await requestStarted
  try {
    const aborted = page.waitForEvent('requestfailed', (request) => new URL(request.url()).pathname === requestPath)
    await toggle(page).click()
    await menu(page).getByRole('link', { name: identity.name }).click()
    await aborted
    release()
    await expect(page).toHaveURL(new URL(prefix + workspacePath(identity.id), page.url()).href)
    await expect(page.locator('.workspace-bar')).toContainText(identity.name)
    await expect(rail(page).getByRole('link', { name: 'CMS' })).toHaveAttribute('href', prefix + foreignPath)
    await expect(page.getByRole('main').getByText(commerce.name)).toHaveCount(0)
    await expect(login(page)).toHaveCount(0)

    await toggle(page).click()
    await menu(page).getByRole('link', { name: commerce.name }).click()
    await expect(rail(page).getByRole('link', { name: 'CMS' })).toHaveAttribute('href', prefix + cmsPath)
    expect(mocked.boardRequests.filter((path) => path === `${workspacePath(commerce.id)}/boards`).length).toBeGreaterThanOrEqual(2)
  } finally {
    release()
  }
})

test('離開工作區後，完成中的接入請求不會把畫面帶回上一區', async ({ page }) => {
  let release!: () => void
  const delayed = new Promise<void>((resolve) => { release = resolve })
  const path = `${workspacePath(commerce.id)}/boards`
  await mockControlCenter(page, 'a', {
    [`POST ${path}`]: async (route) => {
      await delayed
      await route.fulfill({ status: 201, json: { ...cms, id: 'late-board', name: '延遲回傳的看板' } }).catch(() => undefined)
    },
  })
  await page.goto(`${prefix}${workspacePath(commerce.id)}/boards/new?mode=manual`)
  await page.getByLabel('看板名稱').fill('回應延遲試件')
  await page.getByLabel('GitLab 實例').fill('https://gitlab.example.test')
  await page.getByLabel('GitLab Project ID').fill('404')
  await page.getByLabel('憑證參照').first().fill('env:QA_FIXTURE')

  const isConnect = (request: { url(): string; method(): string }) =>
    request.method() === 'POST' && new URL(request.url()).pathname === `${apiPrefix}${path}`
  try {
    await Promise.all([page.waitForRequest(isConnect), page.getByRole('button', { name: '接入並建立看板' }).click()])
    const aborted = page.waitForEvent('requestfailed', isConnect)
    await toggle(page).click()
    await menu(page).getByRole('link', { name: identity.name }).click()
    await aborted
    release()
    await expect(page).toHaveURL(new URL(prefix + workspacePath(identity.id), page.url()).href)
    await expect(page.getByRole('link', { name: '延遲回傳的看板' })).toHaveCount(0)
  } finally {
    release()
  }
})

test('具名使用者各自還原最近選區，失去可見權後回可用首頁', async ({ page }) => {
  const mocked = await mockControlCenter(page)
  await page.goto(prefix + workspacePath(identity.id))
  await expect(page.getByRole('heading', { name: '環境部署總覽' })).toBeVisible()
  await page.goto(`${prefix}/`)
  await expect(page).toHaveURL(new URL(prefix + workspacePath(identity.id), page.url()).href)
  await toggle(page).click()
  await expect(menu(page).getByRole('group', { name: '登入身分' })).toHaveText(members.a.displayName)
  await menu(page).getByRole('button', { name: '登出', exact: true }).click()
  await expect(login(page)).toBeVisible()
  expect(mocked.logoutHeader()).toBe('csrf-fixture-a')
  await expect(rail(page)).toHaveCount(0)

  mocked.next('b')
  await page.goto(`${prefix}/`)
  await signInLdap(page)
  await expect(page).toHaveURL(new URL(prefix + workspacePath(commerce.id), page.url()).href)
  await toggle(page).click()
  await expect(menu(page).getByRole('group', { name: '登入身分' })).toHaveText(members.b.displayName)
  await menu(page).getByRole('button', { name: '登出', exact: true }).click()
  await expect(login(page)).toBeVisible()
  expect(mocked.logoutHeader()).toBe('csrf-fixture-b')

  mocked.next('a')
  mocked.restrictToCommerce()
  await page.goto(prefix + foreignPath)
  await signInLdap(page)
  await expect(page).toHaveURL(new URL(prefix + workspacePath(commerce.id), page.url()).href)
  await toggle(page).click()
  await expect(menu(page).getByRole('link', { name: identity.name })).toHaveCount(0)
})

test('達到工作階段的絕對期限時回登入，保留目前網址', async ({ page }) => {
  await page.clock.install()
  await mockControlCenter(page)
  const path = prefix + workspacePath(commerce.id)
  await page.goto(path)
  await expect(rail(page)).toBeVisible()
  await page.clock.fastForward(65_000)
  await expect(login(page)).toBeVisible()
  await expect(page).toHaveURL(new URL(path, page.url()).href)
  await expect(page.getByText('登入已失效，請重新登入。')).toBeVisible()
  await expect(rail(page)).toHaveCount(0)
})

test('已開啟的選單遇到工作區權限變更時重新確認可見範圍', async ({ page }) => {
  const mocked = await mockControlCenter(page)
  const start = prefix + workspacePath(commerce.id)
  await page.goto(start)
  await toggle(page).click()
  const secondWorkspace = menu(page).getByRole('link', { name: identity.name })
  await expect(secondWorkspace).toBeVisible()
  mocked.restrictToCommerce()
  await secondWorkspace.click()
  await expect(page).toHaveURL(new URL(start, page.url()).href)
  await toggle(page).click()
  await expect(secondWorkspace).toHaveCount(0)
})

for (const native of [true, false]) {
  test(`手機可鍵盤操作更多功能及返回焦點（${native ? '原生' : '相容模式'}）`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await page.emulateMedia({ reducedMotion: 'reduce' })
    if (!native) await page.addInitScript(() => Reflect.deleteProperty(HTMLElement.prototype, 'popover'))
    await mockControlCenter(page)
    await page.goto(prefix + workspacePath(commerce.id))
    await expect(rail(page)).toBeHidden()
    await drawer(page).click()
    await expect(rail(page)).toBeVisible()
    await toggle(page).focus()
    await page.keyboard.press('Enter')
    await expect(menu(page)).toBeVisible()
    await page.keyboard.press('Tab')
    await expect(menu(page).getByRole('link', { name: commerce.name })).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(menu(page)).toBeHidden()
    await expect(toggle(page)).toBeFocused()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)
    await toggle(page).click()
    await menu(page).getByRole('link', { name: identity.name }).click()
    await expect(menu(page)).toBeHidden()
    await expect(page.getByRole('main')).toBeFocused()
    await drawer(page).click()
    await expect(rail(page).getByRole('link', { name: 'CMS' })).toHaveAttribute('href', prefix + foreignPath)
  })
}

test.describe('手機觸控', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })

  test('從深連結開啟服務設定時，導覽自動顯示目前的頁籤', async ({ page }) => {
    await mockControlCenter(page)
    await page.goto(prefix + cmsPath + '/settings')
    const tabs = page.getByRole('navigation', { name: '服務看板功能' })
    const current = tabs.getByRole('link', { name: '接入設定' })
    await expect(current).toHaveAttribute('aria-current', 'page')
    await expect(current).toBeInViewport({ ratio: 1 })
    await page.setViewportSize({ width: 340, height: 740 })
    await expect(current).toBeInViewport({ ratio: 1 })
    await drawer(page).tap()
    await expect(toggle(page)).toBeInViewport()
  })

  test('抽屜可點外或按 Esc 關閉，點選其他工作區時整頁維持在視窗內', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await mockControlCenter(page, 'a', {
      [`GET ${workspacePath(commerce.id)}/boards`]: (route) => route.fulfill({
        json: [cms, { ...staff, name: '跨區客服與後台維運服務' }],
      }),
    })
    await page.goto(prefix + workspacePath(commerce.id))
    await drawer(page).tap()
    await expect(rail(page).getByRole('link', { name: '跨區客服與後台維運服務' })).toBeVisible()
    await expect(page.getByRole('dialog')).toHaveCSS('width', '248px')
    await page.keyboard.press('Escape')
    await expect(drawer(page)).toBeFocused()
    await drawer(page).tap()
    await page.touchscreen.tap(360, 100)
    await expect(drawer(page)).toBeFocused()
    await drawer(page).tap()
    await toggle(page).tap()
    await expect(toggle(page)).toHaveCSS('transition-duration', '0s')
    await expect(menu(page)).toBeVisible()
    await logo(page).focus()
    await page.touchscreen.tap(30, 68)
    await expect(menu(page)).toBeHidden()
    await toggle(page).tap()
    await menu(page).getByRole('link', { name: identity.name }).tap()
    await drawer(page).click()
    await expect(rail(page).getByRole('link', { name: 'CMS' })).toHaveAttribute('href', prefix + foreignPath)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)
  })
})

test('TW-AC05、08 殼層外的工作區對話框與 404 使用深藍主題，僅點遮罩關閉並還原焦點', async ({ page }) => {
  await mockControlCenter(page, 'a', { 'GET /workspaces': (route) => route.fulfill({ json: [] }) })
  await page.goto(prefix + '/')
  const open = page.getByRole('button', { name: '新增工作區' })
  await expect(open).toHaveCSS('background-color', 'rgb(50, 104, 148)')
  await open.click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toHaveCSS('color', 'rgb(28, 41, 59)')
  expect(await dialog.evaluate((el) => getComputedStyle(el, '::backdrop').backgroundColor)).toMatch(/^rgba\(23, 38, 77, 0\.5/)
  await dialog.click({ position: { x: 12, y: 12 } })
  await expect(dialog).toBeVisible()
  await page.mouse.click(4, 4)
  await expect(dialog).toHaveCount(0)
  await expect(open).toBeFocused()
  await page.goto(prefix + '/missing-tw06')
  await expect(page.getByRole('heading', { name: '找不到這個頁面' })).toHaveCSS('color', 'rgb(28, 41, 59)')
  await expect(page.locator('html')).toHaveCSS('background-color', 'rgb(245, 247, 250)')
})
