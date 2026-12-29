import { expect, test } from '@playwright/test'
import { pathToFileURL } from 'node:url'
import { fixtureResponse } from './control-center-pages-fixture'
import { expectVisibleTextInNames } from './accessibility'

const base = process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky/' : '/'
const demoURL = process.env.HUSKY_DEMO_URL

for (const variant of demoURL ? ['Demo'] : ['工作區', 'Lab 原型']) {
  const lab = variant === 'Lab 原型'
  test(variant + '側欄尺寸、鍵盤、選單邊界與手機抽屜', async ({ page }) => {
    if (variant === '工作區') await page.route('**/api/v1/**', route => route.fulfill(fixtureResponse(new URL(route.request().url()))))
    await page.goto(lab ? pathToFileURL('../lab/ui-options/index.html').href : demoURL ?? base)
    if (demoURL) {
      await page.getByRole('button', { name: '以管理身分登入' }).click()
      await expect(page.locator('.cc-current').first()).toBeVisible()
    }
    const bar = page.locator(lab ? '.hs-top' : '.workspace-bar')
    const side = page.locator(lab ? '.hs-side' : '.workspace-rail')
    const mark = side.locator('img')
    const fold = bar.getByRole('button').first()
    const more = side.getByRole('button', { name: lab ? '功能選單' : '更多功能' })
    const menu = side.locator(lab ? '#hs-menu' : '.workspace-tools .utility-panel')
    async function checkMark() {
      await expect(mark).toHaveCSS('width', '38px')
      await expect(mark).toHaveCSS('height', '38px')
      await expect(mark).toHaveCSS('flex-shrink', '0')
      await expect(mark).toHaveCSS('border-width', '0px')
      await expect(mark).toHaveCSS('box-shadow', 'none')
      await expect(mark).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
    }
    async function capture(name: string) {
      if (demoURL && process.env.HUSKY_UI_SCREENS) {
        await page.mouse.move(900, 32)
        await page.screenshot({ path: process.env.HUSKY_UI_SCREENS + '/' + name + '.png' })
      }
    }
    for (const expanded of [true, false]) {
      const width = expanded ? 248 : 68
      await expect(side).toHaveCSS('width', width + 'px')
      await expect(more).toBeInViewport({ ratio: 1 })
      await checkMark()
      await expect(bar).toHaveCSS('height', '64px')
      await expect(fold).toHaveAccessibleName(expanded ? '收合側欄' : '展開側欄')
      await expect(fold).toHaveAttribute('aria-expanded', String(expanded))
      await expect(fold).toHaveCSS('border-radius', '8px')
      await expect(fold).toHaveCSS('border-width', '1px')
      const box = (await fold.boundingBox())!
      expect(box).toMatchObject({ x: width + 20, width: 36, height: 36 })
      expect(Math.abs(box.y + 18 - (await bar.boundingBox())!.y - 32)).toBeLessThanOrEqual(.5)
      const svg = fold.locator('svg:visible')
      await expect(svg).toHaveCSS('width', '22px')
      await expect(svg).toHaveCSS('height', '22px')
      await expect(svg).toHaveAttribute('viewBox', '0 0 24 24')
      await expect(svg).toHaveAttribute('stroke-width', '1.8')
      await expect(svg).toHaveAttribute('stroke', 'currentColor')
      await expect(svg).toHaveAttribute('fill', 'none')
      await expect(svg).toHaveAttribute('stroke-linecap', 'round')
      await expect(svg).toHaveAttribute('stroke-linejoin', 'round')
      await expect(svg.locator('path')).toHaveAttribute('d', expanded
        ? 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM9 3v18m6-12-3 3 3 3'
        : 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM9 3v18m4-12 3 3-3 3')
      await expectVisibleTextInNames(side)
      await expectVisibleTextInNames(bar)
      await capture(expanded ? 'open' : 'collapsed')
      if (!expanded) {
        const active = side.locator('[aria-current=page]').first()
        await active.hover()
        const tip = () => active.evaluate(node => getComputedStyle(node, '::after').content)
        expect(await tip()).toContain('工作區首頁')
        await page.mouse.move(900, 32)
        await active.focus()
        await page.keyboard.press('Tab')
        await page.keyboard.press('Shift+Tab')
        expect(await tip()).toContain('工作區首頁')
      }
      await more.press('Enter')
      await expect(menu).toBeVisible()
      const panel = (await menu.boundingBox())!
      if (expanded) {
        expect(panel).toMatchObject({ x: 14, width: 220 })
        expect(await more.boundingBox()).toMatchObject({ x: 14, width: 220 })
        await capture('menu')
      } else {
        expect(panel.x).toBeGreaterThanOrEqual(width)
        expect(panel.width).toBeGreaterThanOrEqual(220)
      }
      await page.setViewportSize({ width: 1440, height: 260 })
      await expect(menu).toBeInViewport({ ratio: 1 })
      expect(await menu.evaluate(node => node.scrollHeight > node.clientHeight)).toBe(true)
      await page.keyboard.press('Tab')
      await page.keyboard.press('Escape')
      await expect(more).toBeFocused()
      await page.setViewportSize({ width: 1440, height: 900 })
      await more.click()
      await expect(menu).toBeVisible()
      await page.mouse.click(900, 32)
      await expect(menu).toBeHidden()
      await fold.press('Enter')
    }
    await page.setViewportSize({ width: 390, height: 844 })
    await expect(side).toBeHidden()
    await page.getByRole('button', { name: '開啟導覽' }).press('Enter')
    await expect(side).toBeVisible()
    await expect(side).toHaveCSS('width', '248px')
    await expect(fold).toHaveAttribute('aria-expanded', 'true')
    await checkMark()
    await more.press('Enter')
    await expect(menu).toBeInViewport({ ratio: 1 })
    await page.keyboard.press('Escape')
    await expect(more).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(fold).toBeFocused()
    await expect(fold).toHaveAttribute('aria-expanded', 'false')
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)
  })
}

for (const [role, develop, manage] of [['唯讀', false, false], ['開發', true, false], ['管理', true, true]] as const) {
  test(role + '在兩種側欄寬度下保留工作區外掛權限', async ({ page }) => {
    await page.route('**/api/v1/**', route => route.fulfill(fixtureResponse(new URL(route.request().url()))))
    await page.route('**/workspaces/*/plugins/capabilities', route =>
      route.fulfill({ json: { enabled: true, read: true, develop, manage } }))
    await page.goto(base)
    const nav = page.getByRole('navigation', { name: '工作區導覽' })
    for (const width of [248, 68]) {
      await expect(page.locator('.workspace-rail')).toHaveCSS('width', width + 'px')
      await expect(nav.getByRole('link', { name: '外掛元件庫' })).toBeVisible()
      await expect(nav.getByRole('link', { name: 'Docker 映像檔' })).toHaveCount(Number(develop))
      await expect(nav.getByRole('link', { name: '儲存與清理' })).toHaveCount(Number(manage))
      await expect(nav.getByRole('link', { name: '憑證管理' })).toHaveCount(Number(manage))
      if (width === 248) await page.getByRole('button', { name: '收合側欄' }).click()
    }
  })
}
