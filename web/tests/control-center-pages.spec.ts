import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import type { Cell, Overview } from '../src/controlCenterContracts'
import {
  commerce, devColumnId, fixtureIndex, fixtureOverview, fixtureResponse, fixtureStaffPage,
  identity, localCell, sixTicketCell, staff, staffDevVersion, ticketItems, warning,
} from './control-center-pages-fixture'
import type { FixtureResponse } from './control-center-pages-fixture'

const overviewRegion = '各環境現行版本'
const progressPage = '跨服務開發進度'
const progressRegion = '跨服務開發進度矩陣'
const appPath = (path: string) => `${process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky' : ''}${path}`
const staffPath = appPath(`/workspaces/${commerce.id}/boards/${staff.id}`)
const apiRoot = appPath('/api/v1/')
const commerceOverview = `${apiRoot}workspaces/${commerce.id}/overview`
const commerceTickets = `${apiRoot}workspaces/${commerce.id}/tickets`
const staffCellPath = (columnId: string) =>
  `${commerceOverview}/boards/${staff.id}/cells/${encodeURIComponent(columnId)}/tickets`
const staffCellEndpoint = staffCellPath(devColumnId)
const key248 = 'COM-248'

async function mockControlCenter(page: Page, override?: (url: URL) => FixtureResponse | undefined | Promise<FixtureResponse | undefined>) {
  const started: URL[] = []
  const completed: URL[] = []
  // StrictMode 在開發環境重掛載時會中止第一次讀取，只有讀完回應的請求算作完成。
  page.on('requestfinished', (request) => {
    const url = new URL(request.url())
    if (url.pathname.startsWith(apiRoot)) completed.push(url)
  })
  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url())
    started.push(url)
    await route.fulfill(await override?.(url) ?? fixtureResponse(url))
  })
  return { started, completed }
}

function staffRow(page: Page) {
  return page.getByRole('region', { name: overviewRegion }).getByRole('row').filter({
    has: page.getByRole('rowheader', { name: /Staff/ }),
  })
}

function staffDev(data: Overview): Cell {
  return data.rows.find((row) => row.boardId === staff.id)!.cells.find((cell) => cell.columnId === devColumnId)!
}

test('首頁用一支聚合讀取，前五與續頁固定在原版本，警示開同服務卡片', async ({ page }) => {
  let published = false
  const nextOverview = fixtureOverview(commerce, 'overview-commerce-b')
  const nextTarget = staffDev(nextOverview).targets[0]
  nextTarget.current = { ...nextTarget.current!, sha: '123456789abc123456789abc123456789abcdef0', operationId: 'operation-b' }
  const { started, completed } = await mockControlCenter(page, (url) =>
    published && url.pathname === commerceOverview ? { json: nextOverview } : undefined)
  await page.goto(appPath('/'))
  const matrix = page.getByRole('region', { name: overviewRegion })
  await expect(matrix.getByRole('rowheader')).toHaveCount(commerce.boards.length)
  const cells = staffRow(page).getByRole('cell')
  const dev = cells.nth(1)
  await expect(dev.getByTitle('共 6 張主單')).toHaveText('6')
  await expect(dev.getByRole('link')).toHaveText(sixTicketCell.preview)
  await expect(cells.nth(0).getByRole('link', { name: '本機開發' })).toHaveAttribute('href', staffPath)
  await expect(cells.nth(0).getByRole('link', { name: localCell.preview[0] })).toBeVisible()
  await expect(cells.nth(0).getByRole('link', { name: 'COM-243' })).toHaveCount(0)
  await expect(cells.nth(3)).toContainText('待核對')
  await expect(cells.nth(3).getByRole('link', { name: 'dddddddddddd' })).toHaveAttribute('href', `${staffPath}/runs/staff-staging-01`)
  await expect(cells.nth(3).getByRole('button', { name: /現行版本/ })).toHaveCount(0)
  expect(completed.filter(({ pathname }) => pathname.endsWith('/overview')).map(({ pathname }) => pathname))
    .toEqual([commerceOverview])
  expect(started.some(({ pathname }) => pathname.startsWith(`${apiRoot}boards/`))).toBe(false)

  published = true
  const more = dev.getByRole('button', { name: '查看 Staff DEV 全部 6 張工單' })
  await more.press('Enter')
  const dialog = page.getByRole('dialog', { name: 'Staff ／ DEV 工單' })
  await expect(dialog.getByRole('link', { name: 'COM-244' })).toBeVisible()
  await dialog.getByText('DEV 版本證據', { exact: false }).click()
  await expect(dialog.getByText(staffDevVersion.sha, { exact: true })).toBeVisible()
  await expect(dialog.getByRole('link', { name: `Pipeline #${staffDevVersion.pipeline.id}` })).toHaveAttribute('href', staffDevVersion.pipeline.url)
  await dialog.getByRole('button', { name: '載入更多工單' }).click()
  await expect(dialog.getByRole('link', { name: 'COM-243' })).toBeVisible()
  await expect(dialog.getByRole('status')).toHaveText('已顯示 6／6 張工單')
  const pages = started.filter(({ pathname }) => pathname === staffCellEndpoint)
  expect(pages.map(({ searchParams }) => ({
    snapshotId: searchParams.get('snapshotId'), targetId: searchParams.get('targetId'),
    limit: searchParams.get('limit'), cursor: searchParams.get('cursor'),
  }))).toEqual(sixTicketCell.pages.map(({ cursor }) => ({
    snapshotId: 'overview-commerce-a', targetId: sixTicketCell.targetId, limit: '5', cursor,
  })))
  expect(completed.filter(({ pathname }) => pathname === commerceOverview)).toHaveLength(1)
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(more).toBeFocused()
  await page.getByRole('button', { name: '重新載入總覽' }).click()
  await expect(dev.getByRole('button', { name: /現行版本 123456789abc/ })).toBeVisible()
  expect(completed.filter(({ pathname }) => pathname === commerceOverview)).toHaveLength(2)

  const warningSection = page.getByRole('region', { name: '需要協作' })
  await expect(warningSection.getByRole('link', { name: '查看組版' })).toHaveAttribute('href', `${staffPath}/runs/${warning.runId}`)
  await warningSection.getByRole('link', { name: '查看衝突卡片' }).click()
  await expect(page).toHaveURL(new RegExp(`/boards/${staff.id}\\?card=${warning.cardId}&detail=1$`))
  await expect(page.getByRole('dialog', { name: /工單詳情/ }).getByText('src/returns.ts')).toBeVisible()
})

test('作用中的快照可見範圍改變時，移除舊資料並重新讀取總覽', async ({ page }) => {
  const restrictedWorkspace = { ...commerce, boards: [commerce.boards[0]] }
  let scoped = false
  const { completed } = await mockControlCenter(page, (url) => {
    if (url.pathname === staffCellEndpoint) {
      scoped = true
      return { status: 409, json: { code: 'snapshot_scope_changed' } }
    }
    if (scoped && url.pathname === commerceOverview) return { json: fixtureOverview(restrictedWorkspace, 'overview-restricted') }
  })
  await page.goto(appPath('/workspaces/commerce'))
  await staffRow(page).getByRole('button', { name: /全部 6 張工單/ }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByText('可見服務範圍已變更', { exact: false })).toBeVisible()
  await expect(page.locator('.cc-table-overview')).toHaveCount(0)
  expect(completed.filter(({ pathname }) => pathname === commerceOverview)).toHaveLength(1)
  await dialog.getByRole('button', { name: '取得最新總覽' }).click()
  await expect(page.getByRole('region', { name: overviewRegion }).getByRole('rowheader')).toHaveCount(1)
  await expect(page.getByRole('button', { name: '重新載入總覽' })).toBeFocused()
  expect(completed.filter(({ pathname }) => pathname === commerceOverview)).toHaveLength(2)
})

test('正式環境平行槽各有下鑽，聯集去重，待核對槽不顯示現行版', async ({ page }) => {
  const data = fixtureOverview(commerce)
  const dev = staffDev(data)
  const columnId = 'role:PROD'
  const endpoint = staffCellPath(columnId)
  data.columns.push({ id: columnId, kind: 'role', role: 'PROD', label: 'PROD' })
  const blue = { ...dev.targets[0], targetId: 'blue', name: '部署槽 A', environment: 'production/a',
    lastSuccessful: { ...dev.targets[0].current!, runId: 'newer-production',
      sha: 'ffffffffffff0123456789abc123456789abcdef', operationId: 'newer-production-operation' },
    latestFailure: { runId: 'failed-run', operationId: 'failed-op', status: 'ci_failed' as const, at: data.asOf } }
  const green = { ...dev.targets[0], targetId: 'green', name: '部署槽 B', environment: 'production/b' }
  const prod = { ...dev, columnId, targets: [blue, green] }
  const staffCells = data.rows.find((row) => row.boardId === staff.id)!.cells
  const empty = staffCells.find(({ columnId }) => columnId === 'role:SIT')!
  Object.assign(empty, { coverage: 'complete', totalTickets: 0, targets: [
    { targetId: 'sit', name: 'SIT', environment: 'SIT', state: 'empty', current: null, lastSuccessful: null },
  ] } satisfies Partial<Cell>)
  staffCells.push(prod)
  const { started } = await mockControlCenter(page, (url) => {
    if (url.pathname === commerceOverview) return { json: data }
    if (url.pathname === endpoint) return { json: {
      ...fixtureStaffPage(url.searchParams), columnId, targetId: url.searchParams.get('targetId') ?? undefined,
    } }
  })
  await page.goto(appPath('/workspaces/commerce'))
  const cell = staffRow(page).getByRole('cell').last()
  const emptyCell = staffRow(page).getByRole('cell').nth(2)
  await expect(emptyCell.getByText('尚無部署')).toBeVisible()
  await expect(emptyCell.getByTitle('共 0 張主單')).toHaveText('0')
  await expect(cell.getByTitle('共 6 張主單')).toBeVisible()
  await expect(cell.getByRole('link', { name: '最近 CI 失敗' })).toBeVisible()
  await expect(cell.getByRole('link', { name: 'ffffffffffff' }))
    .toHaveAttribute('href', `${staffPath}/runs/newer-production`)
  const buttonA = cell.getByRole('button', { name: /部署槽 A 現行版本/ })
  await expect(buttonA).toHaveText(staffDevVersion.sha.slice(0, 12))
  await buttonA.click()
  await expect(page.getByRole('dialog', { name: /部署槽 A/ }).getByRole('link', { name: key248 })).toBeVisible()
  await page.getByRole('button', { name: '關閉', exact: true }).click()
  await cell.getByRole('button', { name: /部署槽 B 現行版本/ }).click()
  await expect(page.getByRole('dialog', { name: /部署槽 B/ }).getByRole('link', { name: key248 })).toBeVisible()
  await page.keyboard.press('Escape')
  await cell.getByRole('button', { name: /全部 6 張工單/ }).click()
  await expect(page.getByRole('dialog', { name: /PROD 工單/ }).getByRole('link', { name: key248 })).toBeVisible()
  await page.keyboard.press('Escape')
  expect(started.filter(({ pathname }) => pathname === endpoint).map(({ searchParams }) => searchParams.get('targetId')))
    .toEqual(['blue', 'green', null])

  prod.coverage = 'partial'
  prod.totalTickets = null
  green.state = 'unknown'
  green.current = null
  await page.getByRole('button', { name: '重新載入總覽' }).click()
  await expect(cell.getByText('工單成員待核對')).toBeVisible()
  await expect(buttonA).toBeVisible()
  await expect(cell.getByRole('button', { name: /部署槽 B 現行版本|全部 6 張工單/ })).toHaveCount(0)
})

test('跨服務每張主單一列，服務與分支連結精確，計數由伺服器篩選', async ({ page }) => {
  const { completed } = await mockControlCenter(page)
  await page.goto(appPath('/workspaces/commerce/tickets'))
  const matrix = page.getByRole('region', { name: progressRegion })
  const row = matrix.getByRole('row').filter({ has: page.getByRole('rowheader', { name: key248 }) })
  await expect(row).toHaveCount(1)
  await expect(row.locator('.cc-service-chip')).toHaveCount(3)
  for (const [index, board] of commerce.boards.entries()) {
    await expect(row.locator('.cc-service-chip').filter({ hasText: board.name })).toHaveAttribute('data-tone', String(index % 3))
  }
  const cells = row.getByRole('cell')
  await expect(cells.nth(2).getByRole('link', { name: 'CMS' })).toHaveAttribute('href',
    appPath('/workspaces/commerce/boards/commerce-cms?card=cms-248&detail=1'))
  await expect(cells.nth(1).getByRole('link', { name: 'CRM' })).toHaveAttribute('href',
    appPath('/workspaces/commerce/boards/commerce-crm?card=crm-248&detail=1'))
  await cells.nth(1).locator('summary').filter({ hasText: /Staff.*2 個分支/ }).click()
  await expect(cells.nth(1).getByRole('link', { name: 'ticket/COM-248-api' })).toHaveAttribute('href',
    `${staffPath}?card=staff-248-api&detail=1`)
  await expect(cells.nth(1).getByRole('link', { name: 'ticket/COM-248-ui' })).toHaveAttribute('href',
    `${staffPath}?card=staff-248-ui&detail=1`)
  await expect(matrix.getByRole('rowheader', { name: 'COM-247' })).toBeVisible()
  await page.getByRole('checkbox', { name: '只看進度不同' }).check()
  await expect(page.getByRole('status')).toHaveText('1 張主單')
  await expect(matrix.getByRole('rowheader', { name: 'COM-247' })).toHaveCount(0)
  expect(completed.filter(({ pathname }) => pathname === commerceTickets)
    .map(({ searchParams }) => searchParams.get('differentOnly'))).toEqual(['false', 'true'])
  await row.getByRole('link', { name: key248 }).click()
  await expect(page.getByRole('heading', { name: '工單摘要' })).toBeVisible()
  await expect(page).toHaveURL(/\/workspaces\/commerce\/tickets\/COM-248$/)
})

test('跨服務保留環境完整大小寫、平行槽與僅歷史分支', async ({ page }) => {
  const index = fixtureIndex(commerce)
  const qaId = 'env:staging/Canary'
  const prodId = 'role:PROD'
  index.columns.push({ id: qaId, kind: 'environment', label: 'staging/Canary', environment: 'staging/Canary' },
    { id: prodId, kind: 'role', label: 'PROD', role: 'PROD' })
  const current = index.items.find(({ ticketKey }) => ticketKey === key248)!
  const staffProgress = current.services.find(({ boardId }) => boardId === staff.id)!
  staffProgress.branches[0].positions.push({ columnId: qaId, targetId: 'qa' },
    { columnId: prodId, targetId: 'prod-blue' }, { columnId: prodId, targetId: 'prod-green' })
  index.items.push({ ticketKey: 'COM-240', different: false, services: [{ ...staffProgress, branches: [
    { branchRef: 'refs/heads/ticket/COM-240-archived', state: 'not_current', positions: [] },
  ] }] })
  index.totalTickets++
  await mockControlCenter(page, (url) => url.pathname === commerceTickets ? { json: index } : undefined)
  await page.goto(appPath('/workspaces/commerce/tickets'))
  const matrix = page.getByRole('region', { name: progressRegion })
  await expect(matrix.getByRole('columnheader', { name: 'staging/Canary', exact: true })).toBeVisible()
  await expect(matrix.getByRole('columnheader', { name: 'staging/canary', exact: true })).toBeVisible()
  const row = matrix.getByRole('row').filter({ has: page.getByRole('rowheader', { name: key248 }) })
  await expect(row.getByRole('cell').last().getByRole('link')).toHaveText(['Staff prod-blue', 'Staff prod-green'])
  const history = matrix.getByRole('rowheader', { name: /COM-240/ })
  await history.getByText('歷史分支 1').click()
  await expect(history.getByRole('link', { name: 'ticket/COM-240-archived' }))
    .toHaveAttribute('href', appPath('/workspaces/commerce/tickets/COM-240'))
})

test('主單續頁固定篩選和快照，快照到期後由第一頁重取', async ({ page }) => {
  const index = fixtureIndex(commerce, true)
  const firstPage = { ...index, totalTickets: 51, nextCursor: 'page+2',
    items: ticketItems(Array.from({ length: 25 }, (_, i) => `COM-${399 - i}`))
      .map((item) => ({ ...index.items[0], ...item })) }
  const secondPage = { ...firstPage, nextCursor: 'page+3',
    items: ticketItems(Array.from({ length: 25 }, (_, i) => `COM-${374 - i}`))
      .map((item) => ({ ...index.items[0], ...item })) }
  let expired = false
  const { started } = await mockControlCenter(page, (url) => {
    if (url.pathname !== commerceTickets || url.searchParams.get('differentOnly') !== 'true') return
    if (url.searchParams.get('cursor') === 'page+2') return { json: secondPage }
    if (url.searchParams.has('cursor')) {
      expired = true
      return { status: 410, json: { code: 'snapshot_expired' } }
    }
    return { json: expired ? { ...index, snapshotId: 'renewed' } : firstPage }
  })
  await page.goto(appPath('/workspaces/commerce/tickets'))
  await page.getByRole('checkbox', { name: '只看進度不同' }).check()
  await expect(page.getByText('已顯示 25／51 張主單')).toBeVisible()
  await page.getByRole('button', { name: '載入更多主單' }).click()
  await expect(page.getByText('已顯示 50／51 張主單')).toBeVisible()
  await expect(page.getByRole('rowheader')).toHaveCount(50)
  await page.getByRole('button', { name: '載入更多主單' }).click()
  await expect(page.getByText('查詢快照已到期', { exact: false })).toBeVisible()
  await expect(page.getByRole('region', { name: progressRegion })).toHaveCount(0)
  await expect(page.getByRole('button', { name: '重新載入主單' })).toBeFocused()
  await page.getByRole('button', { name: '重新載入主單' }).click()
  await expect(page.getByRole('rowheader', { name: key248 })).toBeVisible()
  const filtered = started.filter(({ pathname, searchParams }) => pathname === commerceTickets
    && searchParams.get('differentOnly') === 'true')
  expect(filtered.map(({ searchParams }) => [...searchParams.entries()])).toEqual([
    [['limit', '25'], ['differentOnly', 'true']],
    [['snapshotId', index.snapshotId], ['cursor', 'page+2'], ['limit', '25'], ['differentOnly', 'true']],
    [['snapshotId', index.snapshotId], ['cursor', 'page+3'], ['limit', '25'], ['differentOnly', 'true']],
    [['limit', '25'], ['differentOnly', 'true']],
  ])
})

test('切區時中止舊讀取，延遲的 401 不蓋掉 B 區同名服務', async ({ page }) => {
  await page.addInitScript((overviewPath) => {
    const fetchFromBrowser = window.fetch.bind(window)
    let attempts = 0
    window.fetch = (input, init) => {
      if (String(input).endsWith(overviewPath)) {
        const attempt = String(++attempts)
        const marker = document.documentElement.dataset
        marker.overviewAttempt = attempt
        init?.signal?.addEventListener('abort', () => { marker.overviewAborted = attempt }, { once: true })
        // 即使底層傳輸忽略中止，舊世代回應也不能使新工作區登出。
        return fetchFromBrowser(input, { ...init, signal: undefined })
      }
      return fetchFromBrowser(input, init)
    }
  }, commerceOverview)
  let release: () => void = () => {}
  const holdA = new Promise<void>((resolve) => { release = resolve })
  const { started, completed } = await mockControlCenter(page, async (url) => {
    if (url.pathname !== commerceOverview) return
    await holdA
    return { status: 401, json: { code: 'unauthenticated' } }
  })
  try {
    await page.goto(appPath('/workspaces/commerce'))
    const workspaceReads = (urls: URL[]) => urls.filter(({ pathname }) => pathname === commerceOverview)
    await expect.poll(() => workspaceReads(started).length).toBeGreaterThan(0)
    const root = page.locator('html')
    const activeAttempt = await root.getAttribute('data-overview-attempt')
    expect(activeAttempt).not.toBeNull()
    await expect(root).not.toHaveAttribute('data-overview-aborted', activeAttempt!)
    await page.getByRole('button', { name: '更多功能' }).click()
    await page.getByRole('link', { name: identity.name, exact: true }).click()
    await expect(root).toHaveAttribute('data-overview-aborted', activeAttempt!)
    await expect(page.getByRole('region', { name: overviewRegion }).getByRole('rowheader')).toHaveText(['CMSidentity/cms'])
    const response = page.waitForResponse((result) => new URL(result.url()).pathname === commerceOverview)
    release()
    expect((await response).status()).toBe(401)
    await expect.poll(() => workspaceReads(completed).length).toBe(workspaceReads(started).length)
    await page.getByRole('link', { name: progressPage }).click()
    const matrix = page.getByRole('region', { name: progressRegion })
    await expect(matrix.getByRole('rowheader', { name: key248 })).toBeVisible()
    await expect(matrix.getByRole('link', { name: 'CMS' })).toHaveAttribute('href',
      appPath('/workspaces/identity/boards/identity-cms?card=identity-cms-248&detail=1'))
    await expect(matrix.getByText('Staff')).toHaveCount(0)
  } finally {
    release()
  }
})

test('首頁有錯誤重試，空工作區仍能從品牌入口返回', async ({ page }) => {
  let recovered = false
  await mockControlCenter(page, (url) => {
    if (!recovered && url.pathname === `${apiRoot}workspaces/empty/overview`) {
      return { status: 500, json: { code: 'internal_error' } }
    }
  })
  await page.goto(appPath('/workspaces/empty'))
  await expect(page.getByRole('alert')).toContainText('HTTP 500')
  recovered = true
  await page.getByRole('button', { name: '重新載入總覽' }).click()
  await expect(page.getByRole('heading', { name: '此工作區尚無可見的服務' })).toBeVisible()
  await expect(page.getByRole('alert')).toHaveCount(0)
  await page.getByRole('link', { name: progressPage }).click()
  await expect(page.getByRole('heading', { name: '此工作區尚無主單' })).toBeVisible()
  await page.getByRole('link', { name: 'Husky 首頁' }).click()
  await expect(page).toHaveURL(/\/workspaces\/empty$/)
  await expect(page.getByRole('heading', { name: '此工作區尚無可見的服務' })).toBeVisible()
})

test('側欄收合後改用手機仍能看完整導覽、前往衝突並回到頂端', async ({ page }) => {
  await mockControlCenter(page)
  await page.goto(appPath('/workspaces/commerce'))
  await page.getByRole('button', { name: '收合側欄' }).click()
  await page.setViewportSize({ width: 390, height: 750 })
  const drawer = page.getByRole('button', { name: '開啟導覽' })
  await drawer.click()
  await expect(page.getByRole('link', { name: progressPage })).toHaveText(progressPage)
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: '合併衝突 1 筆' }).press('Enter')
  const warnings = page.getByRole('heading', { name: '需要協作' })
  await expect(warnings).toBeFocused()
  await expect(warnings).toBeInViewport()
  const link = await page.getByRole('link', { name: '查看衝突卡片' }).boundingBox()
  expect(link!.y + link!.height).toBeLessThanOrEqual(750)
  await drawer.click()
  await page.getByRole('button', { name: '回到頂端' }).click()
  await expect(page.getByRole('main')).toBeFocused()
  await expect(page.getByRole('heading', { name: '環境部署總覽' })).toBeInViewport()
  await page.setViewportSize({ width: 1440, height: 900 })
  await expect(page.getByRole('button', { name: '展開側欄' })).toBeVisible()
  await expect(page.getByRole('combobox', { name: '前往環境' })).toHaveCount(0)
})

test('390px 與減少動態偏好下，兩張矩陣局部捲動並保留列標', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await mockControlCenter(page)
  await page.goto(appPath('/workspaces/commerce'))
  for (const label of [overviewRegion, progressRegion]) {
    if (label === progressRegion) {
      await page.getByRole('button', { name: '開啟導覽' }).click()
      await page.getByRole('link', { name: progressPage }).click()
    }
    const region = page.getByRole('region', { name: label })
    const layout = await region.evaluate((node) => {
      const heading = node.querySelector('tbody th')!
      const left = heading.getBoundingClientRect().left
      node.scrollLeft = node.scrollWidth
      const result = { scrollsLocally: node.scrollLeft > 0, sticky: Math.abs(heading.getBoundingClientRect().left - left) < 1,
        pageWidth: document.documentElement.scrollWidth,
        instantScroll: getComputedStyle(node).scrollBehavior === 'auto' }
      node.scrollLeft = 0
      return result
    })
    expect(layout).toEqual({ scrollsLocally: true, sticky: true, pageWidth: 390, instantScroll: true })
    await region.press('ArrowRight')
    await expect(region).toBeFocused()
    await expect.poll(() => region.evaluate((node) => node.scrollLeft)).toBeGreaterThan(0)
    await page.getByRole('combobox', { name: '前往環境' }).selectOption('env:staging/canary')
    const canary = region.getByRole('columnheader', { name: 'staging/canary' })
    await expect(canary).toBeFocused()
    await expect(canary).toBeInViewport({ ratio: .95 })
    await page.getByRole('combobox', { name: '前往環境' }).selectOption('local')
    await expect(region.getByRole('columnheader', { name: /LOCAL/i })).toBeFocused()
    await expect.poll(() => region.evaluate(node => node.scrollLeft)).toBe(0)
  }
  const height = await page.getByRole('button', { name: '重新載入主單' }).evaluate((node) => node.getBoundingClientRect().height)
  expect(height).toBe(40)
})

test('首頁不等看板清單即讀取並顯示總覽，清單到達後不重新掛載', async ({ page }) => {
  let releaseBoards = () => {}
  const boards = new Promise<void>((resolve) => { releaseBoards = resolve })
  const boardsPath = `${apiRoot}workspaces/${commerce.id}/boards`
  const { started } = await mockControlCenter(page, async (url) => {
    if (url.pathname === boardsPath) await boards
    return undefined
  })
  await page.goto(appPath(`/workspaces/${commerce.id}`))
  const matrix = page.getByRole('region', { name: overviewRegion })
  await expect(matrix.getByRole('rowheader')).toHaveCount(commerce.boards.length)
  const requests = started.filter(({ pathname }) => pathname === commerceOverview).length
  await matrix.evaluate((element) => { element.dataset.kept = 'yes' })
  releaseBoards()
  await expect(page.getByRole('navigation', { name: '工作區導覽' }).getByRole('link', { name: 'Staff' })).toBeVisible()
  await expect(matrix).toHaveAttribute('data-kept', 'yes')
  expect(started.filter(({ pathname }) => pathname === commerceOverview)).toHaveLength(requests)
})

test('找不到的工作區頁面以 h1 標示', async ({ page }) => {
  await mockControlCenter(page)
  await page.goto(appPath(`/workspaces/${commerce.id}/unknown`))
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('找不到這個頁面')
})
