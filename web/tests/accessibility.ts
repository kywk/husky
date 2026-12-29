import { expect, type Locator, type Page } from '@playwright/test'

/** 語音操作以畫面文字觸發控制項，可存取名稱須包含看得到的文字（WCAG 2.5.3）。截斷的名稱以前段比對。 */
export async function expectVisibleTextInNames(page: Page | Locator) {
  const mismatches = await page.locator('button[aria-label], a[aria-label]').evaluateAll((controls) => {
    const plain = (value: string) => value.replace(/[\s\p{P}\p{S}]/gu, '').toLowerCase()
    const visible = (node: Node): string => {
      if (node.nodeType === Node.TEXT_NODE) return node.textContent ?? ''
      if (!(node instanceof HTMLElement) || node.ariaHidden === 'true' || !node.checkVisibility()) return ''
      return Array.from(node.childNodes, visible).join('')
    }
    return controls.map((control) => ({ name: control.getAttribute('aria-label')!, text: visible(control) }))
      .filter(({ name, text }) => !plain(name).includes(plain(text.split('...')[0])))
  })
  expect(mismatches).toEqual([])
}
