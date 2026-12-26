import { expect, test, type Page } from '@playwright/test'
import { commerce, fixtureResponse, staff } from './control-center-pages-fixture'

const base = process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky/' : '/'
const screens = process.env.HUSKY_UI_SCREENS

async function verify(page: Page, scene: string) {
  const width = page.viewportSize()!.width
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width)
  if (screens) await page.screenshot({ path: screens + '/husky-' + scene + '-' + width + '.png', animations: 'disabled' })
}

for (const [width, height] of [[1920, 1080], [1440, 900], [1280, 800], [1024, 768], [390, 844], [640, 400]]) {
  test('登入、工作區導覽與版本明細 ' + width, async ({ page }) => {
    await page.setViewportSize({ width, height })
    await page.emulateMedia({ reducedMotion: 'reduce' })
    let signedIn = false
    await page.route('**/api/v1/**', route => route.fulfill(signedIn
      ? fixtureResponse(new URL(route.request().url()))
      : { status: 401, json: { code: 'unauthenticated' } }))
    await page.route('**/auth/login', route => route.fulfill({ status: 401, json: { code: 'invalid_credentials' } }))
    await page.goto(base)
    await expect(page.getByLabel('企業帳號')).toHaveCSS('height', '48px')
    if (width > 800) expect((await page.locator('.brand-login-visual').boundingBox())!.width).toBeCloseTo(width * .55, 1)
    await verify(page, 'login')
    await page.getByLabel('企業帳號').fill('demo')
    await page.getByLabel('密碼').fill('invalid')
    await page.getByRole('button', { name: '登入' }).click()
    await expect(page.getByLabel('密碼')).toBeFocused()
    await expect(page.getByText(/企業帳號或密碼錯誤/)).toBeVisible()
    await verify(page, 'error')

    signedIn = true
    await page.reload()
    await expect(page.getByRole('rowheader')).toHaveCount(commerce.boards.length)
    await verify(page, 'home')
    const sidebar = page.locator('.workspace-rail')
    const drawer = page.getByRole('button', { name: '開啟導覽' })
    if (width <= 960) {
      await expect(sidebar).toBeHidden()
      await drawer.click()
      await verify(page, 'drawer')
    }
    await expect(sidebar).toHaveCSS('width', width > 960 && width < 1280 ? '68px' : '248px')
    const mark = sidebar.locator('.brand img')
    await expect(mark).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
    await expect(mark).toHaveCSS('padding', '0px')
    await expect(mark).toHaveCSS('border-width', '0px')
    // Vite 可能將小型 SVG 內嵌為 data URL，交給瀏覽器解析兩種來源。
    const [logo, favicon] = await mark.evaluate(async (node: HTMLImageElement) => {
      const icon = document.querySelector<HTMLLinkElement>('link[rel="icon"]')!
      return Promise.all([node.src, icon.href].map(async url => {
        const svg = await (await fetch(url)).text()
        return new DOMParser().parseFromString(svg, 'image/svg+xml').documentElement.outerHTML
      }))
    })
    expect(logo).toContain('fill="#326894"')
    expect(favicon).toBe(logo)
    const more = page.getByRole('button', { name: '更多功能' })
    await more.click()
    await expect(page.getByRole('navigation', { name: '更多功能' })).toBeVisible()
    await verify(page, 'menu')
    await page.keyboard.press('Escape')
    await expect(more).toBeFocused()
    if (width <= 960) {
      await page.keyboard.press('Escape')
      await expect(drawer).toBeFocused()
    } else {
      if (width >= 1280) await page.getByRole('button', { name: '收合側欄' }).click()
      await expect(sidebar).toHaveCSS('width', '68px')
      await page.mouse.move(0, 0)
      await verify(page, 'rail')
      await page.getByRole('button', { name: '展開側欄' }).click()
      await page.reload()
      await expect(sidebar).toHaveCSS('width', '248px')
    }
    await page.getByRole('button', { name: '查看 Staff DEV 全部 6 張工單' }).press('Enter')
    await expect(page.getByRole('dialog').getByRole('link', { name: 'COM-244' })).toBeVisible()
    await verify(page, 'detail')
    await page.keyboard.press('Escape')
    if (width <= 960) await drawer.click()
    await page.getByRole('link', { name: '跨服務開發進度' }).click()
    await expect(page.getByRole('region', { name: '跨服務開發進度矩陣' })).toBeVisible()
    await verify(page, 'progress')
  })
}

test('側欄斷點、焦點提示與偏好，收合選單顯示深連結的目前看板', async ({ page }) => {
  await page.route('**/api/v1/**', route => route.fulfill(fixtureResponse(new URL(route.request().url()))))
  await page.goto(base)
  const sidebar = page.locator('.workspace-rail')
  for (const width of [1280, 1279, 961, 960]) {
    await page.setViewportSize({ width, height: 800 })
    if (width === 960) await expect(sidebar).toBeHidden()
    else await expect(sidebar).toHaveCSS('width', width === 1280 ? '248px' : '68px')
  }
  await page.setViewportSize({ width: 1280, height: 800 })
  await page.getByRole('button', { name: '收合側欄' }).click()
  const [cms] = commerce.boards
  const boards = Array.from({ length: 30 }, (_, i) => ({
    id: 'service-' + i, name: '服務 ' + i, workspaceId: commerce.id, repository: staff.repository,
  }))
  await page.route('**/api/v1/workspaces/' + commerce.id + '/boards', route => route.fulfill({
    json: [cms, ...boards, staff],
  }))
  await page.goto(base + 'workspaces/' + commerce.id + '/boards/' + staff.id)
  await expect(sidebar).toHaveCSS('width', '68px')
  const link = page.getByRole('link', { name: '跨服務開發進度' })
  await page.keyboard.press('Tab')
  await link.focus()
  expect(await link.evaluate(node => getComputedStyle(node, '::after').content)).toContain('跨服務開發進度')
  const services = page.getByRole('button', { name: '服務看板' })
  const menu = page.getByRole('navigation', { name: '服務看板', exact: true })
  await services.press('Enter')
  await expect(menu.getByRole('link')).toHaveCount(boards.length + 2)
  const current = menu.getByRole('link', { name: 'Staff' })
  await expect(current).toHaveAttribute('aria-current', 'page')
  await expect(current).toBeInViewport({ ratio: 1 })
  await page.keyboard.press('Escape')
  await expect(services).toBeFocused()
  await services.click()
  await menu.getByRole('link', { name: 'CMS', exact: true }).click()
  await expect(page).toHaveURL(base + 'workspaces/' + commerce.id + '/boards/' + cms.id)
  await expect(menu).toBeHidden()
})
