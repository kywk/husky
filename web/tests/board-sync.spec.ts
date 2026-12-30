import { expect, test } from '@playwright/test'
import { deploying, lineView, mockApi, runSummary, signIn } from './fixtures'

const lastSuccessfulScanAt = '2026-12-02T00:00:00Z'

test('同步警示區分巡檢、事件及狀態讀取失敗，恢復後可移卡', async ({ page }) => {
  let response = { status: 200, json: {} }
  let lines = lineView()
  const cardId = 'card-pay-124'
  const assignmentId = `assignment-${cardId}`
  const destination = { lineId: 'default', stageId: 'uat', releaseListId: 'release-b' }
  await page.clock.install()
  await mockApi(page, {
    'GET /boards/payments/sync': (route) => route.fulfill(response),
    'GET /boards/payments/lines': (route) => route.fulfill({ json: lines }),
    'PATCH /boards/payments/lines/assignments': (route) => {
      expect(route.request().postDataJSON()).toEqual({
        expectedRevision: lines.revision, operation: 'move', assignmentId, cardId, destinations: [destination],
      })
      lines = {
        ...lines, revision: lines.revision + 1,
        assignments: lines.assignments.map((assignment) => assignment.id === assignmentId
          ? { ...assignment, ...destination, position: 1 }
          : assignment),
      }
      return route.fulfill({ json: lines })
    },
  })
  await signIn(page)
  const status = page.getByRole('status', { name: '分支同步狀態' })
  const card = page.getByRole('region', { name: 'release/20261205', exact: true }).getByRole('listitem')
  const refresh = page.getByRole('button', { name: '重新整理', exact: true })
  await expect(card).toContainText('PAY-124')
  await expect(status).toHaveText('尚無成功巡檢紀錄。')

  const lastScanAt = '2026-12-02T00:05:00Z'
  const scanError = '無法讀取分支清單第二頁'
  const eventError = '事件處理需重試'
  response = { status: 200, json: { lastScanAt, lastSuccessfulScanAt, scanError, eventError } }
  await page.clock.fastForward(5_200)
  await expect(status.getByText('分支同步異常', { exact: true })).toBeVisible()
  await expect(status).toContainText(`分支巡檢失敗。${scanError}`)
  await expect(status).toContainText(`GitLab 事件處理失敗。${eventError}`)
  await expect(status.locator('time')).toHaveAttribute('datetime', lastSuccessfulScanAt)
  await expect(card).toContainText('PAY-124')
  await expect(card.getByText('分支已刪除')).toHaveCount(0)

  response = { status: 200, json: { lastSuccessfulScanAt: lastScanAt, eventError } }
  await page.clock.fastForward(5_200)
  await expect(status).not.toContainText(scanError)
  await expect(status).toContainText(eventError)
  await expect(status.locator('time')).toHaveAttribute('datetime', lastScanAt)

  response = { status: 503, json: { code: 'unavailable' } }
  await refresh.click()
  await expect(status).toHaveText('暫時無法確認分支同步狀態。')
  await expect(card.getByRole('button', { name: '移動 PAY-124' })).toBeEnabled()

  response = { status: 200, json: { lastSuccessfulScanAt: lastScanAt } }
  await page.clock.fastForward(5_200)
  await expect(status).toBeEmpty()
  await expect(card).toContainText('PAY-124')

  await card.getByRole('button', { name: '移動 PAY-124' }).click()
  const dialog = page.getByRole('dialog', { name: '移動卡片' })
  await dialog.getByLabel('目的欄位').selectOption('default/uat/release-b')
  await dialog.getByRole('button', { name: '儲存位置' }).click()
  await expect(card).toHaveCount(0)
  const target = page.getByRole('region', { name: 'release/20261212', exact: true })
  await expect(target.getByRole('listitem').last()).toContainText('PAY-124')
})

test('同步警示只屬於目前可存取的看板，離開看板頁停止查詢', async ({ page }) => {
  const anotherBoard = { ...deploying, id: 'invoices', name: '發票服務' }
  const previousError = '付款服務巡檢失敗'
  let authorized = true
  let anotherSyncReads = 0
  await page.clock.install()
  await mockApi(page, {
    'GET /workspaces/commerce/boards': (route) => route.fulfill({ json: [deploying, anotherBoard] }),
    'GET /boards/invoices': (route) => route.fulfill({ json: anotherBoard }),
    'GET /boards/invoices/lines': (route) => route.fulfill({ json: lineView(anotherBoard) }),
    'GET /boards/invoices/runs/summary': (route) => route.fulfill({ json: { ...runSummary, boardId: anotherBoard.id } }),
    'GET /boards/invoices/archives': (route) => route.fulfill({ json: [] }),
    'GET /boards/invoices/sync': (route) => {
      anotherSyncReads++
      return route.fulfill({ json: {} })
    },
    'GET /boards/payments/sync': (route) => route.fulfill(authorized
      ? { json: { scanError: previousError, lastSuccessfulScanAt } }
      : { status: 403, json: { code: 'forbidden' } }),
  })
  await signIn(page)
  const status = page.getByRole('status', { name: '分支同步狀態' })
  await expect(status).toContainText(previousError)

  await page.getByRole('link', { name: '發票服務', exact: true }).click()
  await expect(status).toHaveText('尚無成功巡檢紀錄。')
  await page.getByRole('link', { name: '發版封存', exact: true }).click()
  await expect(status).toHaveCount(0)
  const stopped = anotherSyncReads
  await page.clock.fastForward(10_400)
  expect(anotherSyncReads).toBe(stopped)

  await page.goBack()
  await expect(status).toHaveText('尚無成功巡檢紀錄。')
  expect(anotherSyncReads).toBeGreaterThan(stopped)
  await page.goBack()
  await expect(status).toContainText(previousError)

  authorized = false
  // 返回時先顯示快取，重讀可能仍在進行，該次輪詢會併入舊請求。須再推進到下一次輪詢。
  await expect(async () => {
    await page.clock.fastForward(5_200)
    await expect(status).toHaveText('暫時無法確認分支同步狀態。', { timeout: 1_000 })
  }).toPass({ timeout: 10_000 })
  await expect(status.locator('time')).toHaveCount(0)
})
