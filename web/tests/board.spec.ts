import { expect, test } from '@playwright/test'
import type { Board, MoveCard, Run, TicketEntry } from '../src/contracts'
import {
  base, conflictRun, conflictedMove, deploying, mockApi, revisionConflict, signIn, unknown,
} from './fixtures'

test('看板拖曳使用 T01 修訂版，衝突後載入最新順序並可重新移動', async ({ page }) => {
  let board = { ...deploying, revision: 13 }
  const requests: MoveCard[] = []
  await mockApi(page, {
    'GET /boards/payments': (route) => route.fulfill({ json: board }),
    'PATCH /boards/payments/cards/card-pay-124': async (route) => {
      const move = route.request().postDataJSON() as MoveCard
      requests.push(move)
      if (requests.length === 1) {
        board = deploying
        await route.fulfill({ status: 409, json: revisionConflict })
        return
      }
      const card = deploying.lists[3].cards[0]
      const lists = board.lists.map((list) => ({
        ...list,
        cards: list.cards.filter(({ id }) => id !== card.id),
      }))
      const destination = lists.find(({ id }) => id === move.destinationListId)!
      const before = move.beforeCardId ? destination.cards.findIndex(({ id }) => id === move.beforeCardId) : -1
      destination.cards.splice(before < 0 ? destination.cards.length : before, 0, card)
      board = { ...board, revision: board.revision + 1, lists }
      await route.fulfill({ json: board })
    },
  })
  await signIn(page)
  const a = page.getByRole('region', { name: 'release/20261205', exact: true })
  const b = page.getByRole('region', { name: 'release/20261212', exact: true })
  const aCard = a.locator('.work-card')
  const bCard = b.locator('.work-card')
  await expect(aCard).toContainText('PAY-124')
  await aCard.dragTo(bCard, { sourcePosition: { x: 12, y: 12 }, targetPosition: { x: 12, y: 8 } })
  await expect(page.getByText('看板順序已有更新，已載入最新順序。請重新移動卡片。')).toBeVisible()
  expect(requests[0]).toEqual(conflictedMove)
  await expect(aCard).toContainText('PAY-124')

  await a.getByRole('button', { name: '移動 PAY-124' }).click()
  const dialog = page.getByRole('dialog', { name: '移動卡片' })
  await dialog.getByLabel('目的欄位').selectOption('release-b')
  await dialog.getByLabel('放置位置').selectOption('card-pay-456')
  await dialog.getByRole('button', { name: '儲存位置' }).click()
  await expect(b.getByRole('listitem')).toHaveCount(2)
  await expect(b.getByRole('listitem').first()).toContainText('PAY-124')
  expect(requests[1]).toEqual({ ...conflictedMove, expectedRevision: 14 })

  await b.getByRole('button', { name: '移動 PAY-124' }).click()
  await dialog.getByLabel('放置位置').selectOption('')
  await dialog.getByRole('button', { name: '儲存位置' }).click()
  await expect(b.getByRole('listitem').last()).toContainText('PAY-124')
  expect(requests[2]).toEqual({ expectedRevision: 15, destinationListId: 'release-b' })
})

test('UAT 區分現行、待核對、佇列與新成功版本，離開看板停止輪詢', async ({ page }) => {
  let board: Board = deploying
  let reads = 0
  let runsReads = 0
  await page.clock.install()
  await mockApi(page, {
    'GET /boards/payments': (route) => {
      reads++
      return route.fulfill({ json: board })
    },
    'GET /boards/payments/runs': (route) => {
      runsReads++
      return route.fulfill({ json: [conflictRun] })
    },
  })
  await signIn(page)
  const info = page.getByRole('button', { name: 'UAT 部署資訊' })
  await info.click()
  const uat = page.getByRole('region', { name: 'UAT 環境' })
  await expect(uat.getByRole('heading', { name: '最近成功' })).toBeVisible()
  await expect(uat.getByRole('link', { name: 'release/20261205 #3' })).toBeVisible()
  await expect(uat.getByRole('link', { name: 'release/20261212 #4' })).toBeVisible()
  await expect(uat.getByText('修訂版 5')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(info).toBeFocused()
  await expect(page.getByRole('link', { name: 'UAT 現行 #3' })).toBeVisible()
  await info.click()

  board = unknown
  await page.clock.fastForward(5_200)
  await expect(uat.getByText('UAT 狀態待確認')).toBeVisible()
  await expect(uat.getByRole('link', { name: 'release/20261205 #3' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('link', { name: 'UAT 現行 #3' })).toHaveCount(0)
  await info.click()
  await page.keyboard.press('Escape')
  await expect(page.getByText('等待核對 UAT')).toBeVisible()
  await info.click()

  const next = {
    ...deploying.environments.UAT!.lastSuccessful!,
    runId: '4', listId: 'release-b', releaseKey: '20261212',
    sha: 'b'.repeat(40), artifactId: 'payments-build-803',
  }
  board = {
    ...deploying,
    environments: { ...deploying.environments, UAT: {
      state: 'confirmed', current: next, lastSuccessful: next, active: null, queue: [],
    } },
  }
  await page.clock.fastForward(5_200)
  await expect(uat.getByRole('heading', { name: 'UAT 現行' })).toBeVisible()
  await expect(uat.getByText('payments-build-803')).toBeVisible()
  await page.keyboard.press('Escape')

  await page.getByRole('link', { name: '工單摘要' }).click()
  await expect(page.getByRole('heading', { name: '工單摘要' })).toBeVisible()
  const stopped = [reads, runsReads]
  await page.clock.fastForward(25_000)
  expect([reads, runsReads]).toEqual(stopped)
})

test('衝突明細保留快照順序、阻塞檔案及未處理步驟', async ({ page }) => {
  await mockApi(page)
  await signIn(page, `${base}/runs/2`)
  const steps = page.getByRole('region', { name: '合併順序' }).getByRole('listitem').filter({ has: page.locator('strong') })
  await expect(steps).toHaveCount(3)
  await expect(steps.nth(0)).toContainText('已合入')
  await expect(steps.nth(1)).toContainText('合併衝突')
  await expect(steps.nth(1)).toContainText('internal/payments/service.go')
  await expect(steps.nth(2)).toContainText('尚未處理')
  await expect(page.getByText('本次組版尚無部署嘗試。')).toBeVisible()
})

test('工作區切換、摘要直達卡片及異區直接網址', async ({ page }) => {
  const legacy = { ...deploying.repository, projectId: '800', path: 'commerce/legacy' }
  const entries: TicketEntry[] = [
    {
      boardId: 'payments', repository: deploying.repository,
      branchRef: deploying.lists[3].cards[0].branchRef, cardId: 'card-pay-124',
      listKind: 'release', releaseKey: '20261205', runId: '3', runStatus: 'deploying', archives: [],
    },
    {
      boardId: 'legacy', repository: legacy, branchRef: 'refs/heads/ticket/PAY-124-legacy',
      listKind: 'sit', runStatus: 'blocked', stepStatus: 'pending', reason: '上游衝突', archives: [],
      failedStep: {
        kind: 'upstream', inputSha: conflictRun.snapshot.baseSha, status: 'conflict',
        conflictFiles: ['internal/payments/service.go'],
      },
    },
  ]
  await mockApi(page, {
    'GET /workspaces/commerce/tickets/PAY-124': (route) => route.fulfill({ json: entries }),
    'GET /runs/99': (route) => route.fulfill({ json: { ...conflictRun, id: '99', boardId: 'another-board' } satisfies Run }),
  })
  await signIn(page)
  await page.getByRole('link', { name: '工單摘要' }).click()
  await page.getByRole('searchbox', { name: '工單編號' }).fill('PAY-124')
  await page.getByRole('button', { name: '查詢工單' }).click()
  await expect(page.getByRole('table').getByRole('row')).toHaveCount(3)
  await expect(page.getByRole('table').getByText('上游衝突')).toBeVisible()
  await expect(page.getByRole('table').getByText('上游步驟')).toBeVisible()
  await expect(page.getByRole('table').getByText('尚未處理')).toBeVisible()
  await expect(page.getByRole('table').getByText('internal/payments/service.go')).toBeVisible()
  await page.getByRole('table').getByRole('link', { name: 'commerce/payments' }).click()
  await expect(page).toHaveURL(/[?]card=card-pay-124$/)
  await expect(page.locator('[data-focused="true"]')).toContainText('PAY-124')

  await page.getByLabel('工作區', { exact: true }).selectOption('ops')
  await expect(page.getByRole('heading', { name: '此工作區尚無服務' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'commerce/payments' })).toHaveCount(0)
  await signIn(page, '/workspaces/ops/boards/payments')
  await expect(page.getByRole('heading', { name: '看板無法開啟' })).toBeVisible()
  await signIn(page, `${base}/runs/99`)
  await expect(page.getByRole('heading', { name: '組版無法開啟' })).toBeVisible()
})
