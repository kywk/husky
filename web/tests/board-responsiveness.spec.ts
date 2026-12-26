import { expect, test } from '@playwright/test'
import type { AssignmentChange } from '../src/deploymentLineContracts'
import { deploying, lineView, mockApi, runSummary, signIn } from './fixtures'

const a = { name: 'release/20261205', exact: true }
const b = { name: 'release/20261212', exact: true }

test('關閉詳情後立即重開同一張卡片，詳情仍會顯示', async ({ page }) => {
  await mockApi(page)
  await signIn(page)
  const open = page.getByRole('button', { name: '開啟 PAY-124 詳情' })
  const detail = page.getByRole('dialog', { name: /工單詳情/ })
  await open.click()
  await expect(detail).toBeVisible()
  // 在關閉事件的同一輪重開，不等網址更新。
  await open.evaluate((button: HTMLElement) => new Promise<void>((resolve) => {
    const dialog = document.querySelector('dialog')!
    dialog.addEventListener('close', () => queueMicrotask(() => { button.click(); resolve() }))
    dialog.close()
  }))
  await expect(detail).toBeVisible()
  await expect(page).toHaveURL(/detail=1/)
  await page.keyboard.press('Escape')
  await expect(detail).toHaveCount(0)
  await expect(page).not.toHaveURL(/detail=1/)
})
