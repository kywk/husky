import { expect, test, type Page } from '@playwright/test'
import { commerce, fixtureResponse } from './control-center-pages-fixture'
import { base as board, mockApi, signIn } from './fixtures'

const base = process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky/' : '/'
const dark = 'rgb(17, 22, 27)'
const light = 'rgb(245, 247, 250)'

const background = (page: Page) => page.evaluate(() => getComputedStyle(document.documentElement).backgroundColor)

async function signedIn(page: Page) {
  await page.route('**/api/v1/**', route => route.fulfill(fixtureResponse(new URL(route.request().url()))))
}

/** 列出可見文字中對比低於 4.5:1，以及輸入框邊框低於 3:1 的項目。停用的控制項不計。 */
function lowContrast(page: Page) {
  return page.evaluate(async () => {
    // 換色過場結束後才量測。
    await Promise.allSettled(document.getAnimations().filter(animation => animation instanceof CSSTransition).map(animation => animation.finished))
    const canvas = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!
    const rgba = (value: string) => {
      canvas.clearRect(0, 0, 1, 1)
      canvas.fillStyle = value
      canvas.fillRect(0, 0, 1, 1)
      const [r, g, b, a] = canvas.getImageData(0, 0, 1, 1).data
      return [r, g, b, a / 255]
    }
    const over = (top: number[], below: number[]) =>
      [0, 1, 2].map(i => top[i] * top[3] + below[i] * (1 - top[3])).concat(1)
    const behind = (element: Element | null) => {
      const layers = []
      for (; element; element = element.parentElement) layers.unshift(rgba(getComputedStyle(element).backgroundColor))
      return layers.reduce((below, layer) => over(layer, below), [255, 255, 255, 1])
    }
    const luminance = (color: number[]) => {
      const [r, g, b] = color.map(value => (value /= 255) <= .03928 ? value / 12.92 : ((value + .055) / 1.055) ** 2.4)
      return .2126 * r + .7152 * g + .0722 * b
    }
    const contrast = (a: number[], b: number[]) => {
      const [high, low] = [luminance(a), luminance(b)].sort((x, y) => y - x)
      return (high + .05) / (low + .05)
    }
    const failures: string[] = []
    let checked = 0
    for (const element of document.body.querySelectorAll('*')) {
      const box = element.getBoundingClientRect()
      if (box.width < 3 || !element.checkVisibility({ visibilityProperty: true })
        || element.closest(':disabled, [aria-disabled="true"]')) continue
      const style = getComputedStyle(element)
      const field = element.matches('input:not([type="checkbox"]), select, textarea')
      if (field || [...element.childNodes].some(node => node.nodeType === 3 && node.textContent!.trim())) {
        checked++
        const below = behind(element)
        const ratio = contrast(over(rgba(style.color), below), below)
        if (ratio < 4.5) failures.push(`${ratio.toFixed(2)} ${element.className} ${element.textContent!.trim().slice(0, 20)}`)
      }
      if (field && parseFloat(style.borderTopWidth)) {
        const below = behind(element.parentElement)
        const ratio = contrast(over(rgba(style.borderTopColor), below), below)
        if (ratio < 3) failures.push(`邊框 ${ratio.toFixed(2)} ${element.outerHTML.slice(0, 80)}`)
      }
    }
    return { checked, failures }
  })
}

test('從更多功能切換主題，選單保持開啟並記住選擇', async ({ page }) => {
  await signedIn(page)
  await page.goto(base)
  expect(await background(page)).toBe(light)
  await page.getByRole('button', { name: '更多功能' }).click()
  const theme = page.getByRole('group', { name: '主題' })
  await expect(theme.getByRole('button', { name: '系統' })).toHaveAttribute('aria-pressed', 'true')
  await theme.getByRole('button', { name: '深色' }).press('Enter')
  await expect(theme.getByRole('button', { name: '深色' })).toHaveAttribute('aria-pressed', 'true')
  await expect(theme.getByRole('button', { name: '系統' })).toHaveAttribute('aria-pressed', 'false')
  await expect(theme).toBeVisible()
  expect(await background(page)).toBe(dark)

  await page.reload()
  expect(await background(page)).toBe(dark)
  await page.getByRole('button', { name: '更多功能' }).click()
  await theme.getByRole('button', { name: '系統' }).click()
  expect(await background(page)).toBe(light)
})

test('預設跟隨系統，手動選擇優先，網址可固定主題且不覆寫偏好', async ({ page }) => {
  await signedIn(page)
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.goto(base)
  expect(await background(page)).toBe(dark)
  await page.emulateMedia({ colorScheme: 'light' })
  expect(await background(page)).toBe(light)
  await page.evaluate(() => window.dogstackTheme!.set('dark'))
  expect(await background(page)).toBe(dark)
  await page.goto(base + '?theme=light')
  expect(await background(page)).toBe(light)
  await page.goto(base)
  expect(await background(page)).toBe(dark)
})

test('登入頁的顯示設定切換主題時保留輸入', async ({ page }) => {
  await page.route('**/api/v1/**', route => route.fulfill({ status: 401, json: { code: 'unauthenticated' } }))
  await page.goto(base)
  await page.getByLabel('企業帳號').fill('demo')
  await page.getByRole('button', { name: '顯示設定' }).click()
  const theme = page.getByRole('group', { name: '主題' })
  await theme.getByRole('button', { name: '深色' }).click()
  await expect(theme).toBeVisible()
  expect(await background(page)).toBe(dark)
  await page.keyboard.press('Escape')
  await expect(theme).toBeHidden()
  await expect(page.getByLabel('企業帳號')).toHaveValue('demo')
  // 插畫區在深色主題仍是淺底，文字用淺色主題的顏色。
  await expect(page.locator('.brand-login-visual')).toHaveCSS('background-color', 'rgb(239, 243, 246)')
  await expect(page.locator('.brand-login-name')).toHaveCSS('color', 'rgb(23, 50, 77)')
  await expect(page.locator('.brand-login-caption')).toHaveCSS('color', 'rgb(50, 104, 148)')
  expect((await lowContrast(page)).failures).toEqual([])
})

for (const [name, path] of [['首頁', base], ['跨服務進度', `${base}workspaces/${commerce.id}/tickets`]]) {
  test(`深色${name}的文字與輸入框對比符合標準`, async ({ page }) => {
    await signedIn(page)
    await page.emulateMedia({ colorScheme: 'dark' })
    await page.goto(path)
    await expect(page.getByRole('main').getByText('COM-248').first()).toBeVisible()
    const { checked, failures } = await lowContrast(page)
    expect(checked).toBeGreaterThan(20)
    expect(failures).toEqual([])
    // 側欄不可比面板亮。
    const [rail, bar] = await page.locator('.workspace-rail, .workspace-bar').evaluateAll(nodes => nodes.map(node =>
      getComputedStyle(node).backgroundColor.match(/\d+/g)!.reduce((sum, value) => sum + Number(value), 0)))
    expect(rail).toBeLessThan(bar)
  })
}

test('深色看板與對話框的文字、輸入框對比符合標準', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' })
  await mockApi(page)
  await signIn(page, base.slice(0, -1) + board)
  const card = page.locator('.work-card').first()
  await expect(card).toBeVisible()
  expect(await card.evaluate(node => getComputedStyle(node).backgroundColor)).toBe('rgb(26, 33, 40)')
  expect((await lowContrast(page)).failures).toEqual([])
  await card.getByRole('button', { name: /^移動/ }).click()
  await expect(page.getByRole('dialog').getByRole('combobox').first()).toBeVisible()
  expect((await lowContrast(page)).failures).toEqual([])
})
