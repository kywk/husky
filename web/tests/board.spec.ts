import { expect, test } from '@playwright/test'
import type { Board, Run, TicketEntry, TicketRunProgress } from '../src/contracts'
import type { Overview, TicketIndexPage } from '../src/controlCenterContracts'
import type { AssignmentChange } from '../src/deploymentLineContracts'
import {
  base, conflictRun, deploying, lineView, mockApi, revisionConflict, runSummary, signIn, unknown,
} from './fixtures'

const commerceTicketsPath = '/workspaces/commerce/tickets'
const queuedRelease = deploying.lists.find(({ releaseKey }) => releaseKey === '20261212')!
const queuedCard = queuedRelease.cards[0]
const queuedTicketPath = `${commerceTicketsPath}/${queuedCard.ticketKey}`
const snapshotTimes = { asOf: '2026-12-03T01:00:00Z', expiresAt: '2026-12-03T01:15:00Z' }
const localColumn = { id: 'local', kind: 'local', label: 'LOCAL' } as const
const commerceTicketIndex: TicketIndexPage = {
  ...snapshotTimes, workspaceId: deploying.workspaceId, snapshotId: 'commerce-tickets', columns: [localColumn],
  totalTickets: 1,
  items: [{
    ticketKey: queuedCard.ticketKey!, different: false, services: [{
      boardId: deploying.id, name: 'payments', repository: deploying.repository,
      branches: [{ cardId: queuedCard.id, branchRef: queuedCard.branchRef, state: 'local', positions: [{ columnId: localColumn.id }] }],
    }],
  }],
}

test('release 批次依指派 ID 拖曳，衝突後載入最新順序並可重新移動', async ({ page }) => {
  let data = lineView(deploying, 13)
  const requests: AssignmentChange[] = []
  const cardId = 'card-pay-124'
  const assignmentId = 'assignment-card-pay-124'
  const destination = { lineId: 'default', stageId: 'uat', releaseListId: 'release-b' }
  const beforeAssignmentId = 'assignment-card-pay-456'
  await mockApi(page, {
    'GET /boards/payments/lines': (route) => route.fulfill({ json: data }),
    'PATCH /boards/payments/lines/assignments': async (route) => {
      const move = route.request().postDataJSON() as AssignmentChange
      requests.push(move)
      if (requests.length === 1) {
        data = lineView(deploying, 14)
        await route.fulfill({ status: 409, json: revisionConflict })
        return
      }
      const first = move.destinations[0]?.beforeAssignmentId
      data = { ...data, revision: data.revision + 1, assignments: [
        { id: assignmentId, cardId, ...destination, position: first ? 0 : 1 },
        { id: beforeAssignmentId, cardId: 'card-pay-456', ...destination, position: first ? 1 : 0 },
      ] }
      await route.fulfill({ json: data })
    },
  })
  await signIn(page)
  const a = page.getByRole('region', { name: 'release/20261205', exact: true })
  const b = page.getByRole('region', { name: 'release/20261212', exact: true })
  const aCard = a.locator('.work-card')
  const bCard = b.locator('.work-card')
  await expect(aCard).toContainText('PAY-124')
  await aCard.locator('.branch').dragTo(bCard, { targetPosition: { x: 12, y: 8 } })
  await expect(page.getByText('看板順序已有更新，已載入最新順序。請重新移動卡片或新增指派。')).toBeVisible()
  const expected = { operation: 'move', assignmentId, cardId, destinations: [{ ...destination, beforeAssignmentId }] }
  expect(requests[0]).toEqual({ ...expected, expectedRevision: 13 })
  await expect(aCard).toContainText('PAY-124')

  await a.getByRole('button', { name: '移動 PAY-124' }).click()
  const dialog = page.getByRole('dialog', { name: '移動卡片' })
  await dialog.getByLabel('目的欄位').selectOption('default/uat/release-b')
  await dialog.getByLabel('放置位置').selectOption(beforeAssignmentId)
  await dialog.getByRole('button', { name: '儲存位置' }).click()
  await expect(b.getByRole('listitem')).toHaveCount(2)
  await expect(b.getByRole('listitem').first()).toContainText('PAY-124')
  expect(requests[1]).toEqual({ ...expected, expectedRevision: 14 })

  const last = b.getByRole('listitem').last()
  const height = await last.evaluate(node => node.getBoundingClientRect().height)
  await b.getByRole('listitem').first().locator('.card-meta').dragTo(last, {
    targetPosition: { x: 12, y: height - 4 },
  })
  await expect(b.getByRole('listitem').last()).toContainText('PAY-124')
  expect(requests[2]).toEqual({ ...expected, expectedRevision: 15, destinations: [destination] })
})

test('長欄位拖曳以少量幾何讀取定位間隙，捲動到欄尾仍可放置', async ({ page }) => {
  const count = 128
  const cards = Array.from({ length: count }, (_, index) => ({
    ...deploying.lists[3].cards[0], id: `dev-${index}`, branchPresent: index % 2 === 0,
  }))
  const board = { ...deploying, lists: deploying.lists.map((list) => list.kind === 'dev' ? { ...list, cards } : list) }
  let data = lineView(board)
  const expectedRevision = data.revision
  const requests: AssignmentChange[] = []
  await mockApi(page, {
    'GET /boards/payments': (route) => route.fulfill({ json: board }),
    'GET /boards/payments/lines': (route) => route.fulfill({ json: data }),
    'PATCH /boards/payments/lines/assignments': (route) => {
      requests.push(route.request().postDataJSON() as AssignmentChange)
      data = { ...data, revision: data.revision + 1 }
      return route.fulfill({ json: data })
    },
  })
  await signIn(page)
  const column = page.getByRole('region', { name: 'DEV', exact: true })
  const entries = column.locator('.work-card')
  await expect(entries).toHaveCount(count)
  const dataTransfer = await page.evaluateHandle(() => new DataTransfer())
  await entries.first().dispatchEvent('dragstart', { dataTransfer })

  const gapIndex = count - 12
  const reads = await column.evaluate((node, index) => {
    const entries = node.querySelectorAll('.work-card')
    entries[index].scrollIntoView({ block: 'center' })
    const clientY = (entries[index - 1].getBoundingClientRect().bottom + entries[index].getBoundingClientRect().top) / 2
    const measure = Element.prototype.getBoundingClientRect
    let reads = 0
    Element.prototype.getBoundingClientRect = function () {
      if (this.matches('.work-card')) reads++
      return measure.call(this)
    }
    try {
      node.dispatchEvent(new DragEvent('dragover', { bubbles: true, cancelable: true, clientY, dataTransfer: new DataTransfer() }))
    } finally {
      Element.prototype.getBoundingClientRect = measure
    }
    return reads
  }, gapIndex)
  await expect(entries.nth(gapIndex)).toHaveAttribute('data-before', 'true')
  expect(reads).toBeLessThanOrEqual(Math.ceil(Math.log2(count + 1)))

  await column.dispatchEvent('dragleave')
  await expect(column.locator('[data-before]')).toHaveCount(0)
  await expect(column).not.toHaveAttribute('data-target')
  await column.dispatchEvent('dragover', { dataTransfer, clientY: 9000 })
  await expect(column).toHaveAttribute('data-target', 'end')
  await entries.first().dispatchEvent('dragend', { dataTransfer })
  await expect(column).not.toHaveAttribute('data-target')
  expect(requests).toHaveLength(0)
  await entries.first().dispatchEvent('dragstart', { dataTransfer })

  await column.evaluate((node) => {
    const last = node.querySelector('.cards')!.lastElementChild!
    last.scrollIntoView({ block: 'center' })
    const clientY = last.getBoundingClientRect().bottom + 1
    node.dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, clientY }))
  })
  await expect(page.getByText('已儲存卡片位置。')).toBeVisible()
  await expect(column).not.toHaveAttribute('data-target')
  expect(requests).toEqual([{
    expectedRevision, operation: 'move', assignmentId: 'assignment-dev-0', cardId: 'dev-0',
    destinations: [{ lineId: 'default', stageId: 'dev' }],
  }])
})

test('UAT 區分現行、待核對、佇列與新成功版本，離開看板停止輪詢', async ({ page }) => {
  let board: Board = deploying
  let reads = 0
  let runsReads = 0
  await page.clock.install()
  await mockApi(page, {
    [`GET ${commerceTicketsPath}`]: (route) => route.fulfill({ json: commerceTicketIndex }),
    'GET /boards/payments': (route) => {
      reads++
      return route.fulfill({ json: board })
    },
    'GET /boards/payments/runs/summary': (route) => {
      runsReads++
      return route.fulfill({ json: runSummary })
    },
  })
  await signIn(page)
  const info = page.getByRole('button', { name: /^UAT .*部署資訊$/ })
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

  await page.getByRole('link', { name: '跨服務開發進度' }).click()
  await expect(page).toHaveURL(commerceTicketsPath)
  await expect(page.getByRole('region', { name: '跨服務開發進度矩陣' })).toBeVisible()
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
  const deployingRun: TicketRunProgress = { runId: '3', runStatus: 'deploying' }
  const blockedRun: TicketRunProgress = {
    runId: '2', runStatus: 'blocked', stepStatus: 'pending', reason: '上游衝突',
    failedStep: {
      kind: 'upstream', inputSha: conflictRun.snapshot.baseSha, status: 'conflict',
      conflictFiles: ['internal/payments/service.go'],
    },
  }
  const entries: TicketEntry[] = [
    {
      boardId: 'payments', repository: deploying.repository,
      branchRef: deploying.lists[3].cards[0].branchRef, cardId: 'card-pay-124',
      listKind: 'release', releaseKey: '20261205', ...deployingRun, archives: [],
      assignments: [{
        id: 'assignment-card-pay-124', lineId: 'default', lineName: '預設', stageId: 'uat', stageName: 'UAT',
        targetId: 'uat', targetName: 'UAT', releaseListId: 'release-a', releaseKey: '20261205',
        targetState: 'deploying', latestRun: deployingRun,
      }],
    },
    {
      boardId: 'legacy', repository: legacy, branchRef: 'refs/heads/ticket/PAY-124-legacy', cardId: 'card-pay-124-legacy',
      listKind: 'sit', ...blockedRun, archives: [],
      assignments: [{
        id: 'assignment-card-pay-124-legacy', lineId: 'default', lineName: '預設', stageId: 'sit', stageName: 'SIT',
        targetId: 'sit', targetName: 'SIT', targetState: 'empty', latestRun: blockedRun,
      }],
    },
  ]
  await mockApi(page, {
    'GET /workspaces/commerce/boards': (route) => route.fulfill({ json: [
      { id: deploying.id, workspaceId: deploying.workspaceId, repository: deploying.repository },
      { id: 'legacy', workspaceId: deploying.workspaceId, repository: legacy },
    ] }),
    [`GET ${commerceTicketsPath}`]: (route) => route.fulfill({ json: commerceTicketIndex }),
    [`GET ${queuedTicketPath}`]: (route) => route.fulfill({ json: [{
      boardId: deploying.id, repository: deploying.repository, branchRef: queuedCard.branchRef,
      cardId: queuedCard.id, listKind: queuedRelease.kind, releaseKey: queuedRelease.releaseKey, archives: [],
    }] satisfies TicketEntry[] }),
    [`GET ${commerceTicketsPath}/PAY-124`]: (route) => route.fulfill({ json: entries }),
    'GET /workspaces/ops/overview': (route) => route.fulfill({ json: {
      ...snapshotTimes, workspaceId: 'ops', snapshotId: 'ops-overview', columns: [localColumn],
      totals: { boards: 0, tickets: 0 }, rows: [], warnings: [],
    } satisfies Overview }),
    'GET /boards/payments/deployment-lines/runs/99': (route) =>
      route.fulfill({ json: { ...conflictRun, id: '99', boardId: 'another-board' } satisfies Run }),
  })
  await signIn(page)
  await page.getByRole('link', { name: '跨服務開發進度' }).click()
  const progress = page.getByRole('region', { name: '跨服務開發進度矩陣' })
  await progress.getByRole('link', { name: queuedCard.ticketKey, exact: true }).click()
  await expect(page).toHaveURL(queuedTicketPath)
  await expect(page.getByRole('heading', { name: '工單摘要' })).toBeVisible()
  const lookup = page.getByRole('searchbox', { name: '工單編號' })
  await expect(lookup).toHaveValue(queuedCard.ticketKey!)
  await lookup.fill('PAY-124')
  await page.getByRole('button', { name: '查詢工單' }).click()
  await expect(page).toHaveURL(`${commerceTicketsPath}/PAY-124`)
  const table = page.getByRole('table')
  await expect(table.getByRole('row')).toHaveCount(3)
  const blocked = table.getByRole('row').filter({ has: page.getByRole('link', { name: 'commerce/legacy' }) })
  await expect(blocked.getByText('上游衝突')).toBeVisible()
  await expect(blocked.getByText('上游步驟')).toBeVisible()
  await expect(blocked.getByText('尚未處理')).toBeVisible()
  await expect(blocked.getByText('internal/payments/service.go')).toBeVisible()
  await expect(blocked.getByRole('link', { name: '組版 #2' })).toHaveAttribute('href', '/workspaces/commerce/boards/legacy/runs/2')
  await table.getByRole('link', { name: 'commerce/payments' }).click()
  await expect(page).toHaveURL(`${base}?card=card-pay-124&detail=1`)
  await page.getByRole('dialog').getByRole('button', { name: '關閉' }).click()
  await expect(page.locator('[data-focused="true"]')).toContainText('PAY-124')

  await page.getByRole('button', { name: '更多功能' }).click()
  await page.getByRole('link', { name: '維運平台' }).click()
  await expect(page).toHaveURL('/workspaces/ops')
  await expect(page.getByRole('heading', { name: '此工作區尚無可見的服務' })).toBeVisible()
  const serviceNav = page.getByRole('navigation', { name: '工作區導覽' })
  await expect(serviceNav.getByRole('link', { name: /^(payments|legacy)$/ })).toHaveCount(0)
  await signIn(page, '/workspaces/ops/boards/payments')
  await expect(page.getByRole('heading', { name: '看板無法開啟' })).toBeVisible()
  await signIn(page, `${base}/runs/99`)
  await expect(page.getByRole('heading', { name: '組版無法開啟' })).toBeVisible()
})

test('長看板名稱在桌面與手機截斷並保留完整提示', async ({ page }) => {
  const name = '跨區支付與清算服務'.repeat(8)
  await mockApi(page, {
    'GET /workspaces/commerce/boards': (route) => route.fulfill({
      json: [{ id: deploying.id, workspaceId: deploying.workspaceId, name, repository: deploying.repository }],
    }),
  })
  await signIn(page)
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 900 })
    const heading = page.locator('.board-title h1')
    await expect(heading).toHaveAttribute('title', name)
    await expect(heading).toHaveText(name.slice(0, 29) + '...')
    await expect(page.locator('.service-links a')).toHaveAttribute('href', base)
    expect(await heading.evaluate((node) => node.getBoundingClientRect().right <= innerWidth)).toBe(true)
  }
})

test('桌機能讀完整單號，清除空結果後可直接重新搜尋', async ({ page }) => {
  await page.setViewportSize({ width: 1366, height: 840 })
  await mockApi(page)
  await signIn(page)
  const key = page.locator('.work-card .card-key span').first()
  await expect(key).toHaveText('PAY-124')
  expect(await key.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true)
  const search = page.getByRole('searchbox', { name: '搜尋單號或分支' })
  await search.fill('no-such-ticket')
  await expect(page.getByText(/沒有符合的工單/)).toBeVisible()
  await page.getByRole('button', { name: '清除篩選' }).press('Enter')
  await expect(search).toBeFocused()
  await expect(key).toBeVisible()
})

test('手機先顯示有工單的欄位，可跳到空欄或切回全欄', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mockApi(page)
  await signIn(page)
  const filter = page.getByRole('checkbox', { name: '只看有工單' })
  const emptyLane = page.locator('.kanban-column[data-kind="local"]')
  await expect(filter).toBeChecked()
  await expect(emptyLane).toBeHidden()
  await expect(page.locator('.kanban .work-card').first()).toBeInViewport()
  await page.getByText('前往欄位', { exact: true }).click()
  await page.getByRole('button', { name: 'local 0 張' }).click()
  await expect(emptyLane).toBeFocused()
  await expect(filter).not.toBeChecked()
  await filter.check()
  await expect(emptyLane).toBeHidden()
  await page.setViewportSize({ width: 1440, height: 900 })
  await expect(emptyLane).toBeVisible()
})

test('雙視窗移卡只接受一次寫入，窄螢幕鍵盤操作保留焦點，舊視窗重載順序', async ({ browser, page }) => {
  const other = await browser.newPage({ viewport: { width: 390, height: 844 } })
  let data = lineView(deploying, 13)
  const requests: AssignmentChange[] = []
  const destination = { lineId: 'default', stageId: 'uat', releaseListId: 'release-b' }
  const [moving, queued] = data.assignments
  try {
    for (const view of [page, other]) {
      await mockApi(view, {
        'GET /boards/payments/lines': route => route.fulfill({ json: data }),
        'PATCH /boards/payments/lines/assignments': route => {
          const change = route.request().postDataJSON() as AssignmentChange
          requests.push(change)
          if (change.expectedRevision !== data.revision) {
            return route.fulfill({ status: 409, json: revisionConflict })
          }
          data = { ...data, revision: 14, assignments: [queued, { ...moving, ...destination, position: 1 }] }
          return route.fulfill({ json: data })
        },
      })
      await signIn(view)
      const source = view.getByRole('region', { name: 'release/20261205', exact: true })
      const card = source.locator('.work-card')
      if (view === page) {
        await card.locator('.branch').dragTo(card)
        await expect(card).toHaveAttribute('data-dragging', 'false')
      }
      await source.getByRole('button', { name: '移動 PAY-124' }).press('Enter')
      await expect(view.getByRole('dialog').getByRole('button', { name: '關閉' })).toBeFocused()
      await view.keyboard.press('Tab')
      await expect(view.getByLabel('目的欄位')).toBeFocused()
      await view.getByLabel('目的欄位').selectOption('default/uat/release-b')
    }
    expect(requests).toHaveLength(0)
    for (const view of [other, page]) {
      await view.getByRole('button', { name: '儲存位置' }).press('Enter')
      const target = view.getByRole('region', { name: 'release/20261212', exact: true })
      if (view === other) await expect(target.getByRole('button', { name: '移動 PAY-124' })).toBeFocused()
      else await expect(view.getByText(/已載入最新順序/)).toBeVisible()
      await expect(target.getByRole('listitem')).toHaveText([/PAY-456/, /PAY-124/])
    }
    const change = { operation: 'move', cardId: moving.cardId, assignmentId: moving.id,
      expectedRevision: 13, destinations: [destination] }
    expect(requests).toEqual([change, change])
  } finally {
    await other.close()
  }
})
