import { expect, test } from '@playwright/test'
import { deploying, mockApi, signIn, unknown } from './fixtures'

test('看板輪詢帶版本標籤，304 沿用畫面資料，內容變更後換新標籤', async ({ page }) => {
  let board = deploying
  let tag = 'W/"v1"'
  const reads: { sent?: string; status: number }[] = []
  await page.clock.install()
  await mockApi(page, {
    'GET /boards/payments': (route) => {
      const sent = route.request().headers()['if-none-match']
      const status = sent === tag ? 304 : 200
      reads.push({ sent, status })
      return status === 304
        ? route.fulfill({ status, headers: { ETag: tag } })
        : route.fulfill({ json: board, headers: { ETag: tag } })
    },
  })
  const poll = async () => {
    const before = reads.length
    await page.clock.runFor(5_000)
    await expect.poll(() => reads.length).toBeGreaterThan(before)
    return reads.at(-1)
  }

  await signIn(page)
  const card = page.getByText('部署中', { exact: false }).first()
  await expect(card).toBeVisible()
  expect(await poll()).toEqual({ sent: 'W/"v1"', status: 304 })
  expect(await poll()).toEqual({ sent: 'W/"v1"', status: 304 })
  await expect(card).toBeVisible()

  board = { ...unknown, revision: deploying.revision + 1 }
  tag = 'W/"v2"'
  expect(await poll()).toEqual({ sent: 'W/"v1"', status: 200 })
  await expect(page.getByText('等待核對 UAT', { exact: true })).toBeVisible()
  // 結構共享後保存的是合併物件，仍須帶新標籤。
  expect(await poll()).toEqual({ sent: 'W/"v2"', status: 304 })
  await expect(page.getByText('等待核對 UAT', { exact: true })).toBeVisible()
})
