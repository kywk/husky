import { expect, test } from '@playwright/test'
import { base, deploying, mockApi, signIn, unknown } from './fixtures'

const readPages = [
  { path: 'runs', tab: '組版紀錄', empty: '尚無組版紀錄' },
  { path: 'archives', tab: '發版封存', empty: '尚無發版封存' },
]

for (const { path, tab, empty } of readPages) {
  test(`${tab}直接開啟與前景停留時不讀取完整看板，回看板取得最新部署`, async ({ page }) => {
    let board = deploying
    let boardReads = 0
    page.on('request', (request) => {
      if (request.method() === 'GET' && new URL(request.url()).pathname === '/api/v1/boards/payments') boardReads++
    })
    await page.clock.install()
    await mockApi(page, {
      'GET /boards/payments': (route) => route.fulfill({ json: board }),
      'GET /boards/payments/runs/history': (route) => route.fulfill({ json: { boardId: board.id, items: [] } }),
    })

    await signIn(page, `${base}/${path}`)
    await expect(page.getByText(empty, { exact: true })).toBeVisible()
    await page.clock.runFor(60_000)
    expect(boardReads).toBe(0)

    board = { ...unknown, revision: deploying.revision + 1 }
    await page.getByRole('link', { name: '看板', exact: true }).click()
    await expect(page.getByText('等待核對 UAT', { exact: true })).toBeVisible()
    expect(boardReads).toBeGreaterThan(0)

    await page.getByRole('navigation', { name: '服務看板功能' })
      .getByRole('link', { name: tab, exact: true }).click()
    await expect(page.getByText(empty, { exact: true })).toBeVisible()
    const readsAfterLeaving = boardReads
    await page.clock.runFor(10_000)
    expect(boardReads).toBe(readsAfterLeaving)
  })
}
