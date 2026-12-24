import { test, expect } from '@playwright/test'
import { base, deploying, lineView, mockApi, signIn } from './fixtures'
import { fixtureResponse } from './control-center-pages-fixture'

const workspace = '/workspaces/commerce'
const ticket = workspace + '/tickets/PAY-124'
const card = deploying.lists[3].cards[0]
const scope = { boardId: deploying.id, cardId: card.id }
const resource = '/boards/payments/cards/' + card.id
const externalUrl = 'https://issues.example.test/PAY-124'

test('首頁和跨服務搜尋共用主單，編輯後直連詳情', async ({ page }) => {
  let fields = { workspaceId: 'commerce', ticketKey: 'PAY-124', title: '', notes: '', externalUrl }
  await page.route('**/api/v1/**', route => {
    const url = new URL(route.request().url())
    if (url.pathname.endsWith(ticket)) return route.fulfill({ json: [{
      ...scope, ...fields, repository: deploying.repository, branchRef: card.branchRef, archives: [],
    }] })
    if (url.pathname.endsWith(ticket + '/metadata')) {
      if (route.request().method() === 'PUT') fields = { ...fields, ...route.request().postDataJSON() }
      return route.fulfill({ json: fields })
    }
    return route.fulfill(fixtureResponse(url))
  })
  for (const path of [workspace, workspace + '/tickets']) {
    await page.goto(path)
    const search = page.getByRole('search', { name: '全域工單搜尋' }).getByRole('searchbox')
    await search.fill(' PAY-124 ')
    await search.press('Enter')
    await expect(page).toHaveURL(ticket)
    await expect(page.getByRole('link', { name: /外部議題/ })).toHaveAttribute('href', externalUrl)
  }
  await page.getByText('編輯主單').click()
  await page.getByLabel('主單標題').fill('付款流程')
  await page.getByLabel('主單備註').fill('驗收中')
  await page.getByText('儲存主單').click()
  await expect(page.getByText('付款流程')).toBeVisible()
  await expect(page.getByText('驗收中')).toBeVisible()
  await expect(page.getByRole('table').getByRole('link').first()).toHaveAttribute('href', base + '?card=' + card.id + '&detail=1')
})

test('分支與異常篩選、詳情移卡同步、封存必填原因', async ({ page }) => {
  const board = structuredClone(deploying)
  const lines = lineView(board)
  let conflict = true
  const second = board.lists.flatMap(list => list.cards).find(item => item.id !== card.id)!
  const secondList = board.lists.find(list => list.cards.includes(second))!
  Object.assign(board.lists[3].cards[0], { branchPresent: false, ticketTitle: '付款流程', externalUrl })
  await mockApi(page, {
    'GET /boards/payments': route => route.fulfill({ json: board }),
    'GET /boards/payments/lines': route => route.fulfill({ json: lines }),
    'GET /boards/payments/runs/summary': route => route.fulfill({ json: { boardId: board.id, lists: [{
      id: '1', listId: secondList.id, status: 'blocked', steps: [{ cardId: second.id, status: 'conflict', inputSha: second.sha }],
    }] } }),
    'PATCH /boards/payments/lines/assignments': route => {
      const input = route.request().postDataJSON()
      expect(input).toMatchObject({ cardId: card.id, expectedRevision: lines.revision })
      lines.revision++
      if (conflict) {
        conflict = false
        return route.fulfill({ status: 409, json: { code: 'revision_conflict' } })
      }
      if (input.operation === 'add') {
        expect(input.destinations[0].stageId).toBe('sit')
        lines.assignments.push({ id: 'extra', cardId: card.id, lineId: 'default', stageId: 'sit', position: 0 })
        return route.fulfill({ json: lines })
      }
      expect(input.operation).toBe('move')
      Object.assign(lines.assignments.find(a => a.cardId === card.id)!, { stageId: 'dev', releaseListId: undefined })
      return route.fulfill({ json: lines })
    },
    ['GET ' + resource]: route => route.fulfill({ json: {
      ...scope, ...card, repository: board.repository, positions: [], conflicts: { items: [] },
      assignments: lines.assignments.filter(a => a.cardId === card.id).map(a => ({ ...a, stageName: a.stageId, lineName: '預設' })),
    } }),
    ['POST ' + resource + '/archive']: route => {
      expect(route.request().postDataJSON()).toEqual({ expectedRevision: board.revision, reason: '取消需求' })
      board.lists[3].cards = []
      return route.fulfill({ json: { archived: true, cardId: card.id, revision: ++board.revision } })
    },
  })
  await signIn(page)
  const search = page.getByLabel('搜尋單號或分支')
  await search.fill('pay-456')
  await expect(page.getByText('符合 1 / 2 張')).toBeVisible()
  await page.getByLabel(/僅看異常/).check()
  await expect(page.getByText('符合 1 / 2 張')).toBeVisible()
  await search.fill('124-api')
  await expect(page.getByText('付款流程')).toBeVisible()
  await page.getByText('清除篩選').click()
  await expect(page.locator('.work-card')).toHaveCount(2)
  await page.getByRole('button', { name: '開啟 PAY-124 詳情' }).click()
  const dialog = page.getByRole('dialog', { name: /工單詳情/ })
  await dialog.getByText('同時發佈').click()
  const add = page.getByRole('dialog', { name: /同時發佈/ })
  await add.getByLabel('SIT').check()
  await add.getByText('新增 1 筆指派').click()
  await expect(dialog.getByText(/已載入最新順序/)).toBeVisible()
  await dialog.getByRole('button', { name: '移動卡片' }).click()
  await page.getByLabel('目的欄位').selectOption('default/dev')
  await page.getByText('儲存位置').click()
  await expect(dialog.getByText('預設 / dev')).toBeVisible()
  await expect(page.locator('[data-column-id="default/dev"]')).toContainText('PAY-124')
  await dialog.getByText('同時發佈').click()
  await add.getByLabel('SIT').check()
  await add.getByText('新增 1 筆指派').click()
  await expect(dialog.getByText('預設 / sit', { exact: true })).toBeVisible()
  await expect(dialog.getByRole('button', { name: /移動卡片/ })).toHaveCount(2)
  await expect(dialog.getByText('封存孤兒卡')).toBeDisabled()
  await dialog.getByLabel(/封存原因/).fill('取消需求')
  await dialog.getByText('封存孤兒卡').click()
  await expect(dialog).toHaveCount(0)
  await expect(page.locator('.work-card')).toHaveCount(1)
})

test('外部議題範本拒絕非 HTTP 連結，回溯重算先預覽再確認', async ({ page }) => {
  const calls: boolean[] = []
  await mockApi(page, {
    'GET /workspaces': route => route.fulfill({ json: [{ id: 'commerce', name: '商務', canManageGitLab: true }] }),
    ['GET ' + workspace + '/settings']: route => route.fulfill({ json: { workspaceId: 'commerce', ticketUrlTemplate: '' } }),
    ['PUT ' + workspace + '/settings']: route => route.fulfill({ json: { workspaceId: 'commerce', ...route.request().postDataJSON() } }),
    'GET /boards/payments/settings': route => route.fulfill({ json: {
      connection: { id: 'hook' }, ticketKeyPattern: 'PAY-.*', ticketBranchPattern: 'ticket/*', environments: {},
    } }),
    'POST /boards/payments/cards/reextract-ticket-keys': route => {
      const { dryRun } = route.request().postDataJSON()
      calls.push(dryRun)
      return route.fulfill({ json: { dryRun, changedCount: 1, changes: [
        { ...scope, branchRef: card.branchRef, oldTicketKey: '', newTicketKey: 'PAY-124' },
      ] } })
    },
  })
  await signIn(page, workspace + '/gitlab')
  const template = page.getByLabel('外部議題連結範本')
  await template.fill('javascript:{ticketKey}')
  await expect(page.getByText('儲存連結範本')).toBeDisabled()
  await template.fill('https://issues.example.test/{ticketKey}')
  await page.getByText('儲存連結範本').click()
  await expect(page.getByText('已儲存外部議題連結範本。')).toBeVisible()
  await page.getByRole('link', { name: 'payments', exact: true }).click()
  await page.getByRole('link', { name: '接入設定' }).click()
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.getByText('GitLab 連線與入站 Webhook').click()
  await page.getByText('複製 Webhook 路徑').click()
  await expect(page.getByText('已複製路徑')).toBeVisible()
  await page.getByText('回溯重算既有卡片單號').click()
  await page.getByText('預覽重算結果').click()
  await expect(page.getByText(/待辨識 → PAY-124/)).toBeVisible()
  expect(calls).toEqual([true])
  await page.getByText('確認執行重算').click()
  await expect(page.getByText('已重算並變更 1 張卡片。')).toBeVisible()
  expect(calls).toEqual([true, false])
})
