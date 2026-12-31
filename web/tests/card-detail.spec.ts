import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import type { Board, Card } from '../src/contracts'
import type { CardComment, CardCommentInput, CardDetail, CardMergeRequest } from '../src/cardDetailContracts'
import { boardUrl, cardDetailUrl, runUrl } from '../src/routes'
import { loadControlCenterCC01 } from './control-center-fixture'
import { lineView, signInLdap } from './fixtures'

const cc01 = loadControlCenterCC01()
const staff = cc01.workspaces[0].boards.find((board) => board.id === 'commerce-staff')!
const identity = cc01.workspaces[1].boards[0]
const warning = cc01.expected.overview.warning
const prefix = process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky' : ''
const staffPath = prefix + boardUrl(staff.workspaceId, staff.id)
const primary = 'staff-248-api'
const csrf = 'cc06-session-fixture'
const stamp = '2026-12-03T02:00:00Z'

function view(board: typeof staff): Board {
  const cards = (stage: string): Card[] => board.cards.filter((card) => card.plannedStage === stage).map((card) => ({
    ...card, sha: 'a'.repeat(40), branchPresent: true, updatedAt: stamp,
  }))
  return { id: board.id, workspaceId: board.workspaceId, repository: board.repository, revision: 2,
    environments: {}, lists: [
      { id: 'local', kind: 'local', revision: 1, cards: cards('LOCAL') },
      { id: 'dev', kind: 'dev', revision: 1, cards: cards('DEV') },
      { id: 'sit', kind: 'sit', revision: 1, cards: cards('SIT') },
    ] }
}

async function mockCollaboration(page: Page) {
  const comments = new Map<string, CardComment[]>()
  const posted: CardCommentInput[] = []
  let loseWriteResponse = true
  let signedIn = true
  let detailRequests = 0
  let mrMode: 'ready' | 'stale' | 'empty' | 'error' | 'denied' | 'expired' = 'ready'
  await page.route('**/auth/logout', async (route) => {
    expect(route.request().headers()['x-csrf-token']).toBe(csrf)
    signedIn = false
    await route.fulfill({ status: 204 })
  })
  const session = { user: { id: 'operator', displayName: '驗收成員甲' }, csrfToken: csrf,
        expiresAt: new Date(Date.now() + 3_600_000).toISOString() }
  await page.route('**/auth/login', async (route) => {
    signedIn = true
    await route.fulfill({ json: session })
  })
  await page.route('**/api/v1/**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname.split('/api/v1')[1]
    if (!signedIn) return route.fulfill({ status: 401, json: { code: 'unauthenticated' } })
    const fixed: Record<string, unknown> = {
      '/session': session,
      '/workspaces': cc01.workspaces,
      ...Object.fromEntries(cc01.workspaces.map(({ id, boards }) => [`/workspaces/${id}/boards`, boards])),
    }
    if (fixed[path]) return route.fulfill({ json: fixed[path] })
    const [, kind, boardId, resource, cardId, operation] = path.split('/')
    const board = cc01.workspaces.flatMap(({ boards }) => boards).find(({ id }) => id === boardId)
    const notFound = () => route.fulfill({ status: 404, json: { code: 'not_found' } })
    if (kind !== 'boards' || !board) return notFound()
    if (!resource) return route.fulfill({ json: view(board) })
    if (resource === 'sync') return route.fulfill({ json: { lastSuccessfulScanAt: stamp } })
    if (resource === 'lines') return route.fulfill({ json: lineView(view(board)) })
    if (path.endsWith('/runs/summary')) return route.fulfill({ json: { boardId, lists: [] } })
    const fixture = board.cards.find(({ id }) => id === cardId)
    if (resource !== 'cards' || !fixture) return notFound()
    const scope = { boardId, cardId }
    const mr = (id: string, source: string): CardMergeRequest => ({
      provider: 'gitlab', id, iid: id, title: `變更 ${source}`, state: id === '184' ? 'opened' : 'merged',
      url: `https://gitlab.example.test/${board.repository.path}/-/merge_requests/${id}`, updatedAt: stamp,
      source: { repository: board.repository, branchRef: `refs/heads/feat/${source}` },
      target: { repository: board.repository, branchRef: fixture.branchRef },
    })
    if (!operation) {
      detailRequests++
      const assignments = lineView(view(board)).assignments.filter((entry) => entry.cardId === cardId)
        .map((entry) => ({ ...entry, lineName: '預設', stageName: fixture.plannedStage }))
      const positions = board.targets.flatMap(({ current, id, environment }) => current?.cardIds.includes(cardId) ? [{
        columnId: `role:${environment}`, targetId: id,
        version: { ...current, candidateId: current.runId, operationId: current.runId },
      }] : [])
      const step = board.targets.find(({ id }) => id === warning.targetId)?.latestRun?.steps?.find((step) => step.cardId === cardId)
      const items = step ? [{ runId: warning.runId, stepOrdinal: 0, inputSha: step.inputSha, conflictFiles: step.conflictFiles ?? [] }] : []
      const detail: CardDetail = { ...scope, repository: board.repository, branchRef: fixture.branchRef, ticketKey: fixture.ticketKey,
        archived: false, assignments, positions, conflicts: { items } }
      return route.fulfill({ json: detail })
    }
    if (operation === 'incoming-merge-requests') {
      const cursor = url.searchParams.get('cursor')
      if (mrMode === 'error') return route.fulfill({ status: 502, json: { code: 'mr_unavailable' } })
      if (mrMode === 'denied') return route.fulfill({ status: 403, json: { code: 'mr_access_denied' } })
      if (mrMode === 'expired' && cursor) return route.fulfill({ status: 410, json: { code: 'snapshot_expired' } })
      const state = mrMode === 'stale' ? 'stale' : 'ready'
      const result = mrMode === 'empty' || cardId !== warning.cardId ? { items: [] }
        : cursor ? { items: [mr('183', 'fixtures')] }
        : { items: [mr('184', 'validation')], nextCursor: 'mr-page-2' }
      return route.fulfill({ json: { ...scope, ...result, state, fetchedAt: stamp, provider: 'gitlab' } })
    }
    if (operation === 'comments') {
      const key = `${boardId}/${cardId}`
      const items = comments.get(key) ?? []
      if (request.method() === 'GET') return route.fulfill({ json: { ...scope, items } })
      expect(request.headers()['x-csrf-token']).toBe(csrf)
      expect(request.headers().authorization).toBeUndefined()
      const input = request.postDataJSON() as CardCommentInput
      posted.push(input)
      const previous = items.find((item) => item.id === input.clientRequestId)
      if (previous) return route.fulfill({ json: previous })
      const item: CardComment = { ...scope, author: { id: 'operator', displayName: '驗收成員甲' }, body: input.body,
        createdAt: stamp, id: input.clientRequestId }
      comments.set(key, [...items, item])
      if (loseWriteResponse) {
        loseWriteResponse = false
        return route.abort('failed')
      }
      return route.fulfill({ status: 201, json: item })
    }
    return notFound()
  })
  return { posted, detailRequests: () => detailRequests, setMR: (mode: typeof mrMode) => { mrMode = mode } }
}

test('CC-AC05 雙擊與鍵盤開啟、返回焦點、證據與 MR 各狀態', async ({ page }) => {
  const mock = await mockCollaboration(page)
  await page.goto(`${staffPath}?card=${warning.cardId}`)
  const tile = page.locator(`[data-card-id="${warning.cardId}"]`)
  const button = tile.getByRole('button', { name: '開啟 COM-246 詳情' })
  await expect(tile).toHaveAttribute('data-focused', 'true')
  expect(mock.detailRequests()).toBe(0)
  await tile.locator('.branch').dblclick()
  const detail = page.getByRole('dialog', { name: /工單詳情/ })
  const mr = detail.getByRole('region', { name: '合併請求' })
  await expect(detail).toBeVisible()
  await expect(page).toHaveURL(/detail=1/)
  await expect(detail.getByText('src/returns.ts', { exact: true })).toBeVisible()
  await expect(detail.getByRole('link', { name: `組版 #${warning.runId}` })).toHaveAttribute('href', prefix + runUrl(staff.workspaceId, staff.id, warning.runId))
  await detail.getByRole('tab', { name: '合併請求' }).click()
  await expect(mr.getByRole('link', { name: /變更 validation/ })).toHaveAttribute('href', /merge_requests\/184$/)
  await expect(mr.getByText('審查中', { exact: true })).toBeVisible()
  await mr.getByRole('button', { name: '更多合併請求' }).click()
  await expect(mr.getByText('已合併', { exact: true })).toBeVisible()

  const refresh = mr.getByRole('button', { name: '重新整理合併請求' })
  mock.setMR('stale')
  await refresh.click()
  await expect(mr.getByText('GitLab 暫時無法更新', { exact: false })).toBeVisible()
  mock.setMR('expired')
  await mr.getByRole('button', { name: '更多合併請求' }).click()
  await expect(mr.getByRole('alert')).toContainText('清單已過期')
  mock.setMR('denied')
  await refresh.click()
  await expect(mr.getByRole('alert')).toContainText('GitLab 拒絕存取')
  await expect(mr.getByRole('link')).toHaveCount(0)
  mock.setMR('error')
  await refresh.click()
  await expect(mr.getByRole('alert')).toContainText('暫時無法從 GitLab 取得')
  // 方向鍵、Home、End 移到哪一頁就顯示哪一頁，合併請求失敗不影響其他分頁。
  const tab = (name: string) => detail.getByRole('tab', { name })
  await tab('合併請求').press('Home')
  await expect(tab('概要')).toBeFocused()
  await expect(detail.getByText('src/returns.ts', { exact: true })).toBeVisible()
  await tab('概要').press('End')
  await expect(tab('討論串')).toHaveAttribute('aria-selected', 'true')
  await expect(detail.getByText('還沒有留言。')).toBeVisible()
  await tab('討論串').press('ArrowLeft')
  await expect(mr).toBeVisible()
  mock.setMR('empty')
  await refresh.click()
  await expect(mr.getByText('目前沒有以此分支為目標的合併請求。')).toBeVisible()

  await page.keyboard.press('Escape')
  await expect(detail).toHaveCount(0)
  await expect(button).toBeFocused()
  await button.press('Enter')
  await expect(detail).toBeVisible()
})

test('CC-AC05 具名留言保留本文、重送只一筆，且不跨卡或工作區', async ({ page }) => {
  const mock = await mockCollaboration(page)
  await page.goto(prefix + cardDetailUrl(staff.workspaceId, staff.id, primary))
  const detail = page.getByRole('dialog', { name: /工單詳情/ })
  await expect(detail.getByText('預設 / SIT')).toBeVisible()
  await expect(detail.getByRole('link', { name: 'DEV', exact: true })).toBeVisible()
  const discussion = detail.getByRole('tab', { name: '討論串' })
  await discussion.click()
  const input = detail.getByLabel('新增留言')
  const note = '請核對折扣 <b>純文字</b>'
  await input.fill(note)
  await detail.getByRole('tab', { name: '概要' }).click()
  await expect(input).toBeHidden()
  await discussion.click()
  await expect(input).toHaveValue(note)
  const submit = detail.getByRole('button', { name: '送出留言' })
  await submit.click()
  await expect(detail.getByRole('alert')).toContainText('留言送出失敗')
  await expect(input).toHaveValue(note)
  await submit.click()
  await expect(detail.getByText(note, { exact: true })).toHaveCount(1)
  await expect(detail.getByRole('region', { name: '討論串' }).getByText('驗收成員甲')).toBeVisible()
  expect(mock.posted).toHaveLength(2)
  expect(mock.posted[0].clientRequestId).toBe(mock.posted[1].clientRequestId)
  await detail.getByRole('button', { name: '關閉', exact: true }).click()
  await expect(page.getByRole('region', { name: '工單欄位' })).toBeFocused()
  await page.getByRole('button', { name: '更多功能', exact: true }).click()
  await page.getByRole('navigation', { name: '更多功能', exact: true })
    .getByRole('button', { name: '登出', exact: true }).click()
  await signInLdap(page)
  await expect(page).toHaveURL(new URL(`${staffPath}?card=${primary}`, page.url()).href)
  const primaryTile = page.locator(`[data-card-id="${primary}"]`)
  await primaryTile.getByRole('button', { name: '開啟 COM-248 詳情' }).click()
  await discussion.click()
  await expect(detail.getByText(note, { exact: true })).toBeVisible()
  await page.reload()
  await discussion.click()
  await expect(detail.getByText(note, { exact: true })).toBeVisible()
  for (const path of [cardDetailUrl(staff.workspaceId, staff.id, 'staff-248-ui'),
    cardDetailUrl(identity.workspaceId, identity.id, 'identity-cms-248')]) {
    await page.goto(prefix + path)
    await discussion.click()
    await expect(detail.getByText('還沒有留言。')).toBeVisible()
    await expect(detail.getByText(note, { exact: true })).toHaveCount(0)
  }
})

test.describe('CC-AC05 手機 390 × 844', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } })
  test('點觸卡片詳情，對話框維持在視窗內', async ({ page }) => {
    await mockCollaboration(page)
    await page.goto(staffPath)
    await page.locator(`[data-card-id="${primary}"]`).getByRole('button', { name: '開啟 COM-248 詳情' }).tap()
    const detail = page.getByRole('dialog', { name: /工單詳情/ })
    await expect(detail.getByText('預設 / SIT')).toBeVisible()
    const bounds = await detail.boundingBox()
    expect(bounds).not.toBeNull()
    expect(bounds!.x).toBeGreaterThanOrEqual(0)
    expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(390)
    expect(bounds!.y + bounds!.height).toBeLessThanOrEqual(844)
    await detail.getByRole('button', { name: '關閉', exact: true }).tap()
    await expect(detail).toHaveCount(0)
  })
})

test('本人留言編輯與刪除，其他作者只可閱讀', async ({ page }) => {
  await mockCollaboration(page)
  const scope = { boardId: staff.id, cardId: primary }
  const items: CardComment[] = ['operator', 'other'].map(id => ({
    ...scope, id, author: { id, displayName: id }, body: id, createdAt: stamp,
  }))
  await page.route('**/cards/' + primary + '/comments**', route => {
    const req = route.request()
    if (req.method() === 'GET') return route.fulfill({ json: { ...scope, items } })
    expect(req.headers()['x-csrf-token']).toBe(csrf)
    expect(req.url()).toMatch(/comments\/operator$/)
    if (req.method() === 'PATCH') {
      Object.assign(items[0], req.postDataJSON(), { updatedAt: stamp })
      return route.fulfill({ json: items[0] })
    }
    expect(req.method()).toBe('DELETE')
    items.shift()
    return route.fulfill({ status: 204 })
  })
  await page.goto(staffPath + '?card=' + primary + '&detail=1')
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('tab', { name: '討論串' }).click()
  await dialog.getByText('編輯留言').click()
  await dialog.getByLabel('修改留言').fill('更新交接')
  await dialog.getByText('儲存留言').click()
  await expect(dialog.getByText(/已編輯/)).toBeVisible()
  await expect(dialog.getByText('更新交接')).toBeVisible()
  await dialog.getByText('刪除留言').click()
  await dialog.getByText('確認刪除').click()
  await expect(dialog.getByText('更新交接')).toHaveCount(0)
  await expect(dialog.getByText('編輯留言')).toHaveCount(0)
  await expect(dialog.locator('.card-comment-body')).toHaveText('other')
})
