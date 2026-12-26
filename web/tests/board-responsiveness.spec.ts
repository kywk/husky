import { expect, test } from '@playwright/test'
import type { AssignmentChange } from '../src/deploymentLineContracts'
import { deploying, lineView, mockApi, runSummary, signIn } from './fixtures'

const a = { name: 'release/20261205', exact: true }
const b = { name: 'release/20261212', exact: true }

test('放下卡片立即顯示在目的欄，寫入失敗後回到原位並說明原因', async ({ page }) => {
  let respond = () => {}
  const held = new Promise<void>((resolve) => { respond = resolve })
  let sent: AssignmentChange | undefined
  await mockApi(page, {
    'PATCH /boards/payments/lines/assignments': async (route) => {
      sent = route.request().postDataJSON() as AssignmentChange
      await held
      await route.fulfill({ status: 503, json: { message: '部署線暫時無法寫入。' } })
    },
  })
  await signIn(page)
  const source = page.getByRole('region', a).locator('.work-card')
  const target = page.getByRole('region', b).locator('.work-card')
  await source.locator('.branch').dragTo(target, { targetPosition: { x: 12, y: 8 } })

  await expect(target).toHaveCount(2)
  await expect(target.first()).toContainText('PAY-124')
  await expect(source).toHaveCount(0)
  await expect(page.getByText('正在儲存位置或重新載入…')).toBeVisible()
  // 尚未儲存時不能再次移動。
  await expect(target.first().getByRole('button', { name: '移動 PAY-124' })).toBeDisabled()
  expect(sent?.expectedRevision).toBe(4)

  respond()
  await expect(page.getByRole('alert').filter({ hasText: '部署線暫時無法寫入。' })).toBeVisible()
  await expect(source).toContainText('PAY-124')
  await expect(target).toHaveCount(1)
})

test('部署線與組版摘要輪詢未變更時以 304 沿用畫面資料', async ({ page }) => {
  const reads: Record<string, number[]> = { lines: [], summary: [] }
  const tagged = (name: 'lines' | 'summary', json: unknown) => (route: Parameters<Parameters<typeof page.route>[1]>[0]) => {
    const tag = `W/"${name}"`
    const status = route.request().headers()['if-none-match'] === tag ? 304 : 200
    reads[name].push(status)
    return status === 304 ? route.fulfill({ status, headers: { ETag: tag } }) : route.fulfill({ json, headers: { ETag: tag } })
  }
  await page.clock.install()
  await mockApi(page, {
    'GET /boards/payments/lines': tagged('lines', lineView()),
    'GET /boards/payments/runs/summary': tagged('summary', runSummary),
  })
  await signIn(page)
  await expect(page.getByRole('region', a).locator('.work-card')).toContainText('PAY-124')
  for (let round = 0; round < 2; round++) await page.clock.runFor(5_000)
  await expect.poll(() => [reads.lines.at(-1), reads.summary.at(-1)]).toEqual([304, 304])
  await expect(page.getByRole('region', a).locator('.work-card')).toContainText('PAY-124')
})

test('返回看板先顯示上次內容，讀取完成後更新', async ({ page }) => {
  let board = deploying
  let hold: Promise<void> | undefined
  await mockApi(page, {
    'GET /boards/payments': async (route) => {
      await hold
      await route.fulfill({ json: board }).catch(() => {})
    },
  })
  await signIn(page)
  const card = page.getByRole('region', a).locator('.work-card')
  await expect(card).toContainText('PAY-124')
  await page.getByRole('link', { name: '組版紀錄', exact: true }).click()
  await expect(card).toHaveCount(0)

  let release = () => {}
  hold = new Promise((resolve) => { release = resolve })
  board = { ...deploying, revision: deploying.revision + 1, lists: deploying.lists.map((list) => ({
    ...list, cards: list.cards.map((item) => item.ticketKey === 'PAY-124' ? { ...item, ticketTitle: '更新後的標題' } : item),
  })) }
  await page.getByRole('link', { name: '看板', exact: true }).click()
  await expect(card).toContainText('PAY-124')
  await expect(card).not.toContainText('更新後的標題')
  release()
  await expect(card).toContainText('更新後的標題')
})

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
