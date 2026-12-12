import { expect, test } from '@playwright/test'
import { loadControlCenterCC01 } from './control-center-fixture'
import { deploying, lineView, mockApi, signIn } from './fixtures'
import type { WebhookDelivery, WebhookEndpoint, WebhookEndpointInput } from '../src/webhookContracts'

const fixture = loadControlCenterCC01()
const scenario = fixture.expected.overview.warning
const source = fixture.workspaces.find(({ id }) => id === scenario.workspaceId)!.boards.find(({ id }) => id === scenario.boardId)!
const board = { ...deploying, ...source }
const base = `/workspaces/${board.workspaceId}/boards/${board.id}`
const path = `/boards/${board.id}/deployment-lines/targets/${scenario.targetId}/webhooks`

test('CC-AC09 從部署目標管理多個端點、修訂衝突與投遞重試', async ({ page }, info) => {
  const items: WebhookEndpoint[] = []
  const failed: WebhookDelivery = {
    id: 'cc09-delivery-1', eventId: 'cc09-event-1', type: 'deploy_failed', endpointRevision: 1,
    createdAt: '2026-12-03T02:00:00Z', lastAttemptAt: '2026-12-03T02:02:00Z',
    state: 'failed', attemptCount: 6, lastHttpStatus: 503, lastErrorCode: 'http_status',
  }
  let conflict = true
  let retries = 0
  let reads = 0
  const saves: (WebhookEndpointInput & { expectedRevision?: number })[] = []
  await mockApi(page, {
    [`GET /workspaces/${board.workspaceId}/boards`]: (route) => route.fulfill({ json: [board] }),
    [`GET /boards/${board.id}`]: (route) => route.fulfill({ json: board }),
    [`GET /boards/${board.id}/lines`]: (route) => route.fulfill({ json: lineView(board) }),
    [`GET ${path}`]: async (route) => {
      reads++
      expect(new URL(route.request().url()).searchParams.get('includeDeleted')).toBe('true')
      await route.fulfill({ json: { boardId: board.id, targetId: scenario.targetId, items } })
    },
    [`POST ${path}`]: async (route) => {
      const input = route.request().postDataJSON() as WebhookEndpointInput
      saves.push(input)
      const { name, format, url, events, enabled } = input
      const item = { id: `endpoint-${items.length + 1}`, revision: 1, name, format, url, events, enabled, signingConfigured: true }
      items.push(item)
      await route.fulfill({ status: 201, json: item })
    },
    [`PUT ${path}/endpoint-1`]: async (route) => {
      const input = route.request().postDataJSON() as WebhookEndpointInput & { expectedRevision: number }
      saves.push(input)
      if (conflict) {
        expect(input.expectedRevision).toBe(1)
        conflict = false
        items[0] = { ...items[0], name: '另一位操作者的設定', revision: 2 }
        await route.fulfill({ status: 409, json: { code: 'revision_conflict', currentRevision: 2 } })
        return
      }
      expect(input.expectedRevision).toBe(2)
      const { name, url, events, enabled } = input
      items[0] = { ...items[0], name, url, events, enabled, revision: 3 }
      await route.fulfill({ json: items[0] })
    },
    [`DELETE ${path}/endpoint-2`]: async (route) => {
      expect(new URL(route.request().url()).searchParams.get('expectedRevision')).toBe('1')
      items[1] = { ...items[1], enabled: false, deletedAt: '2026-12-03T02:14:00Z' }
      await route.fulfill({ status: 204 })
    },
    [`GET ${path}/endpoint-2/deliveries`]: async (route) => {
      const params = new URL(route.request().url()).searchParams
      const current = items[1].deletedAt ? { ...failed, state: 'cancelled', lastErrorCode: 'endpoint_changed' }
        : retries ? { ...failed, state: 'pending', nextAttemptAt: '2026-12-03T02:12:00Z' } : failed
      await route.fulfill({
        json: params.has('cursor') ? { items: [{ ...failed, id: 'older-delivery', eventId: 'older-event', state: 'delivered',
          attemptCount: 1, lastHttpStatus: 204, lastErrorCode: undefined }] }
          : { items: [current], nextCursor: 'older-page' },
      })
    },
    [`POST ${path}/endpoint-2/deliveries/${failed.id}/retry`]: async (route) => {
      retries++
      await route.fulfill({ status: 202, json: { ...failed, state: 'pending' } })
    },
  })
  await signIn(page, base)
  const entry = page.getByRole('button', { name: 'DEV 欄位設定' })
  await entry.click()
  const dialog = page.getByRole('dialog')
  const deploymentTab = dialog.getByRole('tab', { name: '環境與 CI/CD' })
  const webhookTab = dialog.getByRole('tab', { name: '外部 Webhook' })
  await expect(dialog.getByRole('tab')).toHaveCount(3)
  await deploymentTab.focus()
  await page.keyboard.press('ArrowRight')
  await expect(dialog.getByRole('tab', { name: '產物下載' })).toBeFocused()
  await page.keyboard.press('ArrowRight')
  await expect(webhookTab).toBeFocused()
  await expect(webhookTab).toHaveAttribute('aria-selected', 'false')
  expect(reads).toBe(0)
  await page.keyboard.press('Space')
  await expect(dialog.getByRole('tabpanel', { name: '外部 Webhook' })
    .getByText('此目標尚未設定通知端點。')).toBeVisible()
  const add = dialog.getByRole('button', { name: '新增 Webhook' })
  const save = dialog.getByRole('button', { name: '儲存端點' })
  for (const [name, event] of [['組版提醒', '合併失敗'], ['部署警示', '部署失敗']]) {
    await add.click()
    await expect(dialog.getByLabel('名稱', { exact: true })).toBeFocused()
    await dialog.getByLabel('名稱', { exact: true }).fill(name)
    await dialog.getByLabel('Webhook URL').fill('https://hooks.example.test/releases')
    await dialog.getByLabel('簽章金鑰參照').fill('ref:qa-webhook-key')
    if (name === '組版提醒') {
      await save.click()
      await expect(dialog.getByRole('alert')).toHaveText('請至少選擇一個通知事件。')
      await expect(dialog.getByRole('checkbox', { name: event })).toBeFocused()
    }
    await dialog.getByRole('checkbox', { name: event }).check()
    await save.click()
    await expect(dialog.getByRole('status').filter({ hasText: `已儲存 ${name}。` })).toBeVisible()
  }
  expect(saves.slice(0, 2).map(({ events }) => events)).toEqual([['merge_failed'], ['deploy_failed']])
  await dialog.getByRole('button', { name: '編輯 組版提醒' }).click()
  await expect(dialog.getByLabel('簽章金鑰參照')).toHaveValue('')
  await dialog.getByLabel('名稱', { exact: true }).fill('合併與部署通知')
  await dialog.getByRole('checkbox', { name: '部署成功' }).check()
  await dialog.getByRole('checkbox', { name: '啟用此端點' }).uncheck()
  await save.click()
  await expect(dialog.getByText('另一位操作者的設定', { exact: true })).toBeVisible()
  await expect(dialog.getByLabel('名稱', { exact: true })).toHaveValue('合併與部署通知')
  await expect(save).toBeDisabled()
  await dialog.getByRole('button', { name: '採用修訂 2 繼續編輯' }).click()
  await save.click()
  await expect(dialog.getByText('已停用', { exact: true })).toBeVisible()
  expect(saves[3]).toMatchObject({ expectedRevision: 2, enabled: false, events: ['merge_failed', 'deploy_succeeded'] })
  expect(saves[3]).not.toHaveProperty('signingKeyRef')

  await dialog.getByRole('button', { name: '查看 部署警示 的投遞紀錄' }).click()
  await expect(dialog.getByText(/HTTP 503/)).toBeVisible()
  await dialog.getByRole('button', { name: '載入更多投遞' }).click()
  await expect(dialog.getByText('older-event')).toBeVisible()
  await dialog.getByRole('button', { name: '重試投遞' }).click()
  await expect(dialog.getByText('已排入重試。')).toBeVisible()
  await expect(dialog.getByText(failed.id)).toBeVisible()
  expect(retries).toBe(1)
  await dialog.getByRole('button', { name: '移除 部署警示' }).click()
  await dialog.getByRole('button', { name: '確認移除' }).click()
  await expect(dialog.getByText('已移除的端點（1）')).toBeVisible()
  await expect(dialog.getByText(failed.id)).toBeVisible()
  await expect(dialog.getByText('已取消', { exact: true })).toBeVisible()
  const screenshot = info.outputPath('cc09-desktop.png')
  await page.screenshot({ path: screenshot })
  await info.attach('CC09 desktop', { path: screenshot, contentType: 'image/png' })
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await expect(entry).toBeFocused()
})

test('CC-AC09 窄螢幕可由實體目標開啟通知設定', async ({ page }, info) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mockApi(page, {
    [`GET /workspaces/${board.workspaceId}/boards`]: (route) => route.fulfill({ json: [board] }),
    [`GET /boards/${board.id}/lines`]: (route) => route.fulfill({ json: lineView(board) }),
    [`GET /boards/${board.id}/settings`]: (route) => route.fulfill({ json: { productionEnvironment: 'release/live' } }),
    [`GET /boards/${board.id}/deployment-lines/targets/%40legacy-prod/webhooks`]: (route) => route.fulfill({
      json: { boardId: board.id, targetId: '@legacy-prod', items: [] },
    }),
    [`GET ${path}`]: (route) => route.fulfill({ json: {
      boardId: board.id, targetId: scenario.targetId, items: [{
        id: 'wide-endpoint', name: '驗收通知', format: 'husky', url: `https://hooks.example.test/${'release'.repeat(35)}`,
        enabled: true, revision: 1, signingConfigured: true, events: ['deploy_succeeded'],
      }],
    } }),
  })
  await signIn(page, `${base}/lines/settings?section=targets`)
  const entry = page.getByRole('button', { name: '部署目標設定', exact: true })
  await entry.click()
  const dialog = page.getByRole('dialog', { name: '部署目標 · DEV' })
  await expect(dialog.getByRole('tab')).toHaveText(['環境與 CI/CD', '產物下載', '外部 Webhook'])
  await dialog.getByRole('tab', { name: '外部 Webhook' }).click()
  await expect(dialog.getByText('驗收通知')).toBeVisible()
  await dialog.getByRole('button', { name: '編輯 驗收通知' }).click()
  await expect(dialog.getByLabel('Webhook URL')).toBeVisible()
  expect(await dialog.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true)
  const screenshot = info.outputPath('cc09-mobile.png')
  await page.screenshot({ path: screenshot })
  await info.attach('CC09 mobile', { path: screenshot, contentType: 'image/png' })
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await expect(entry).toBeFocused()
  await page.getByRole('button', { name: '正式部署的外部 Webhook' }).click()
  const formal = page.getByRole('dialog', { name: '部署目標 · release/live' })
  await expect(formal.getByText('此目標尚未設定通知端點。')).toBeVisible()
})

test('HD-AC21 聊天端點只送出網址參照，畫面不顯示聊天網址', async ({ page }) => {
  const items: WebhookEndpoint[] = []
  const saves: WebhookEndpointInput[] = []
  await mockApi(page, {
    [`GET /workspaces/${board.workspaceId}/boards`]: (route) => route.fulfill({ json: [board] }),
    [`GET /boards/${board.id}`]: (route) => route.fulfill({ json: board }),
    [`GET /boards/${board.id}/lines`]: (route) => route.fulfill({ json: lineView(board) }),
    [`GET ${path}`]: (route) => route.fulfill({ json: { boardId: board.id, targetId: scenario.targetId, items } }),
    [`POST ${path}`]: async (route) => {
      const input = route.request().postDataJSON() as WebhookEndpointInput
      saves.push(input)
      const { name, format, events, enabled } = input
      const item = { id: 'chat-endpoint', revision: 1, name, format, events, enabled, signingConfigured: false }
      items.push(item)
      await route.fulfill({ status: 201, json: item })
    },
  })
  await signIn(page, base)
  await page.getByRole('button', { name: 'DEV 欄位設定' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('tab', { name: '外部 Webhook' }).click()
  await dialog.getByRole('button', { name: '新增 Webhook' }).click()
  await dialog.getByLabel('名稱', { exact: true }).fill('發版頻道')
  await dialog.getByLabel('Webhook URL').fill('https://hooks.example.test/typed-by-mistake')
  await dialog.getByLabel('通知格式').selectOption('slack')
  await expect(dialog.getByLabel('Webhook URL')).toHaveCount(0)
  await expect(dialog.getByLabel('簽章金鑰參照')).toHaveCount(0)
  await dialog.getByLabel('網址參照').fill('ref:release-chat-url')
  await dialog.getByRole('checkbox', { name: '部署成功' }).check()
  await dialog.getByRole('button', { name: '儲存端點' }).click()
  await expect(dialog.getByText('Slack · 網址由平台參照提供')).toBeVisible()
  expect(saves).toEqual([{ name: '發版頻道', format: 'slack', events: ['deploy_succeeded'], enabled: true, urlRef: 'ref:release-chat-url' }])
  await dialog.getByRole('button', { name: '編輯 發版頻道' }).click()
  await expect(dialog.getByLabel('網址參照')).toHaveValue('')
})
