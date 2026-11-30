import { expect, test } from '@playwright/test'
import { mockApi, signIn } from './fixtures'

test('手機導覽可以用鍵盤收合，選取功能後回到內容', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mockApi(page)
  await signIn(page)
  const menu = page.getByRole('button', { name: /展開導覽|收合導覽/ })
  const nav = page.getByRole('navigation', { name: '工作區導覽' })

  await expect(menu).toHaveAttribute('aria-expanded', 'false')
  await expect(nav).toBeHidden()
  await menu.click()
  await nav.getByRole('link', { name: '工單摘要' }).focus()
  await page.keyboard.press('Escape')
  await expect(menu).toBeFocused()
  await expect(nav).toBeHidden()

  await menu.click()
  await nav.getByRole('link', { name: '工單摘要' }).click()
  await expect(page).toHaveURL(/\/tickets$/)
  await expect(menu).toHaveAttribute('aria-expanded', 'false')
  await expect(nav).toBeHidden()
})
