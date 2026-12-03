import { expect, test } from '@playwright/test'
import type { CardDetail } from '../src/cardDetailContracts'
import type { Board, BoardConfiguration, Card, Run } from '../src/contracts'
import type { AssignmentChange, DeploymentLineSettings, TargetRuntime } from '../src/deploymentLineContracts'
import { runUrl, ticketUrl } from '../src/routes'
import { loadControlCenterCC01 } from './control-center-fixture'
import { base, lineView, mockApi, signIn } from './fixtures'

const fixture = loadControlCenterCC01()
const staff = fixture.workspaces[0].boards.find(({ name }) => name === 'Staff')!
const staffBase = `/workspaces/${staff.workspaceId}/boards/${staff.id}`
const prefix = process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky' : ''
const dev = staff.targets.find(({ id }) => id === 'dev')!
const confirmed = dev.current!
const localCard = staff.cards.find(({ ticketKey }) => ticketKey === 'COM-241')!

function cards(): Card[] {
  return staff.cards.map((card) => ({ ...card, branchPresent: true, sha: confirmed.sha, updatedAt: confirmed.deployedAt }))
}

const settings: BoardConfiguration = {
  baseBranch: 'main', ticketBranchPattern: 'ticket/*', ticketBranchPatterns: ['ticket/*', 'hotfix/*'],
  ticketKeyPattern: '([A-Z]+-[0-9]+)', scanIntervalSeconds: 300, debounceSeconds: 10, debounceMaxSeconds: 60,
  environments: { DEV: 'DEV', SIT: 'SIT', UAT: 'UAT' },
  connection: { id: 'cc04', baseUrl: staff.repository.instance, credentialRef: 'env:CC04_TEST' },
}

test('CC-AC04 五個服務分頁、取消拖卡和鍵盤移卡，依固定版本展開完整工單', async ({ page }) => {
  const source = cards()
  const board: Board = {
    id: staff.id, name: staff.name, workspaceId: staff.workspaceId, repository: staff.repository, environments: {}, revision: 1,
    lists: [{ id: 'local', kind: 'local', revision: 1, cards: source }],
  }
  let lines = lineView(board)
  lines.targets.push({ id: 'staging', name: '灰度驗證', environment: 'staging/canary' })
  let runtimeReads = 0
  const writes: AssignmentChange[] = []
  const upstream = { runId: 'staff-upstream', sha: '1'.repeat(40), deploymentId: 'upstream-42' }
  const scope = { boardId: staff.id, cardId: localCard.id }
  const cardPath = `/boards/${scope.boardId}/cards/${scope.cardId}`
  function run(id: string, ids: string[], sha: string, inherit?: typeof upstream): Run {
    return {
      id, boardId: staff.id, environment: 'DEV', listId: 'dev', createdAt: confirmed.deployedAt,
      previewRef: 'refs/heads/preview/dev/cc04', status: 'succeeded', candidateSha: sha, steps: [], deployments: [],
      snapshot: { listRevision: 1, baseSha: 'b'.repeat(40), upstream: inherit,
        cards: ids.map((id) => ({ ...source.find((card) => card.id === id)!, cardId: id })) },
    }
  }
  await mockApi(page, {
    'GET /workspaces/commerce/boards': (route) => route.fulfill({ json: [staff] }),
    [`GET /boards/${staff.id}`]: (route) => route.fulfill({ json: board }),
    [`GET ${cardPath}`]: (route) => {
      const detail: CardDetail = {
        ...scope, repository: staff.repository, branchRef: localCard.branchRef, ticketKey: localCard.ticketKey,
        archived: false, positions: [], conflicts: { items: [] },
        assignments: lines.assignments.filter(({ cardId }) => cardId === scope.cardId)
          .map((assignment) => ({ ...assignment, lineName: '預設', stageName: 'DEV' })),
      }
      return route.fulfill({ json: detail })
    },
    [`GET ${cardPath}/comments`]: (route) => route.fulfill({ json: { ...scope, items: [] } }),
    [`GET ${cardPath}/incoming-merge-requests`]: (route) =>
      route.fulfill({ json: { ...scope, items: [], provider: 'gitlab', state: 'ready', fetchedAt: confirmed.deployedAt } }),
    [`GET /boards/${staff.id}/sync`]: (route) => route.fulfill({ json: { lastSuccessfulScanAt: confirmed.deployedAt } }),
    [`GET /boards/${staff.id}/runs/summary`]: (route) => route.fulfill({ json: { boardId: staff.id, lists: [] } }),
    [`GET /boards/${staff.id}/runs/history`]: (route) => route.fulfill({ json: { boardId: staff.id, items: [] } }),
    [`GET /boards/${staff.id}/archives/page`]: (route) => route.fulfill({ json: { items: [] } }),
    [`GET /boards/${staff.id}/settings`]: (route) => route.fulfill({ json: settings }),
    [`GET /boards/${staff.id}/lines`]: (route) => route.fulfill({ json: lines }),
    [`PATCH /boards/${staff.id}/lines/assignments`]: (route) => {
      const change = route.request().postDataJSON() as AssignmentChange
      writes.push(change)
      if (writes.length === 1) {
        lines = { ...lines, revision: lines.revision + 1 }
        return route.fulfill({ status: 500, json: { code: 'internal_error', message: '移卡暫時失敗。' } })
      }
      lines = { ...lines, revision: lines.revision + 1, assignments: change.destinations.map((destination) => ({
        ...destination, id: 'assignment-cc04', cardId: change.cardId, position: 0,
      })) }
      return route.fulfill({ json: lines })
    },
    [`GET /boards/${staff.id}/deployment-lines/targets/dev/runtime`]: (route) => {
      runtimeReads++
      const data: TargetRuntime = { targetId: 'dev', targetEnvironment: 'DEV', state: 'confirmed', queue: [],
        current: { ...confirmed, lineId: 'default', stageId: 'dev' },
        latest: { runId: dev.latestRun!.id, lineId: 'default', stageId: 'dev', status: 'blocked' },
      }
      return route.fulfill({ json: data })
    },
    [`GET /boards/${staff.id}/deployment-lines/runs/${confirmed.runId}`]: (route) =>
      route.fulfill({ json: run(confirmed.runId, confirmed.cardIds.slice(0, -1), confirmed.sha, upstream) }),
    [`GET /boards/${staff.id}/deployment-lines/runs/${upstream.runId}`]: (route) =>
      route.fulfill({ json: run(upstream.runId, confirmed.cardIds.slice(-1), upstream.sha) }),
  })
  await signIn(page, prefix + staffBase)
  await expect(page.getByRole('heading', { name: 'Staff' })).toBeVisible()
  await expect(page.getByText(staff.repository.path!, { exact: true })).toBeVisible()
  const tabs = page.getByRole('navigation', { name: '服務看板功能' })
  await expect(tabs.getByRole('link')).toHaveText(['看板', '環境部署', '組版紀錄', '發版封存', '接入設定'])
  for (const name of ['組版紀錄', '發版封存', '接入設定']) {
    await tabs.getByRole('link', { name }).click()
    await expect(page.getByRole('heading', { name, exact: true })).toBeVisible()
    await expect(tabs.getByRole('link', { name })).toHaveAttribute('aria-current', 'page')
  }
  await expect(page.getByText('/api/v1/hooks/gitlab/cc04', { exact: false })).toBeVisible()
  await tabs.getByRole('link', { name: '看板', exact: true }).click()
  const local = page.getByRole('region', { name: 'local', exact: true })
  const card = local.locator('.work-card').filter({ hasText: localCard.ticketKey })
  const detail = page.getByRole('dialog', { name: /工單詳情/ })
  const detailButton = { name: `開啟 ${localCard.ticketKey} 詳情`, exact: true }
  await card.locator('.branch').dblclick()
  await expect(detail.getByText(localCard.branchRef, { exact: true })).toBeVisible()
  await expect(detail.getByText('還沒有留言。')).toBeVisible()
  await expect(detail.getByRole('link', { name: '查看工單的部署進度' }))
    .toHaveAttribute('href', prefix + ticketUrl(staff.workspaceId, localCard.ticketKey))
  await expect(page).toHaveURL(({ searchParams }) => searchParams.get('line') === 'default' &&
    searchParams.get('card') === localCard.id && searchParams.get('detail') === '1')
  await page.keyboard.press('Escape')
  await expect(card.getByRole('button', detailButton)).toBeFocused()

  await page.evaluate(() => window.scrollTo(0, 0))
  const transfer = await page.evaluateHandle(() => new DataTransfer())
  await card.dispatchEvent('dragstart', { dataTransfer: transfer })
  await expect(card).toHaveAttribute('data-dragging', 'true')
  const lane = (await local.boundingBox())!
  await local.dispatchEvent('dragover', { dataTransfer: transfer, clientX: lane.x + 30, clientY: 892 })
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(0)
  await card.dispatchEvent('dragend', { dataTransfer: transfer })
  await expect(card).toHaveAttribute('data-dragging', 'false')
  expect(writes).toHaveLength(0)

  const destination = page.getByRole('region', { name: 'DEV', exact: true })
  const recovered = page.waitForResponse((response) => writes.length === 1 && response.request().method() === 'GET' &&
    new URL(response.url()).pathname.endsWith(`/${staff.id}/lines`))
  await card.dispatchEvent('dragstart', { dataTransfer: transfer })
  await destination.dispatchEvent('drop')
  await expect(page.getByText('移卡暫時失敗。')).toBeVisible()
  await recovered
  await expect(card).toBeVisible()

  const moveButton = card.getByRole('button', { name: `移動 ${localCard.ticketKey}` })
  await expect(moveButton).toBeEnabled()
  await moveButton.press('Enter')
  const move = page.getByRole('dialog', { name: '移動卡片' })
  await move.getByLabel('目的欄位').selectOption('default/dev')
  await move.getByRole('button', { name: '儲存位置' }).press('Enter')
  await expect(destination.getByText(localCard.ticketKey!, { exact: true })).toBeVisible()
  await expect(destination.getByRole('button', { name: `移動 ${localCard.ticketKey}` })).toBeFocused()
  expect(writes).toEqual([4, 5].map((expectedRevision) => ({ cardId: localCard.id, expectedRevision,
    operation: 'add', destinations: [{ lineId: 'default', stageId: 'dev' }] })))
  const assignedDetail = destination.getByRole('button', detailButton)
  await assignedDetail.press('Enter')
  await expect(detail.getByText('預設 / DEV', { exact: true })).toBeVisible()
  await expect(page).toHaveURL(({ searchParams }) => searchParams.get('assignment') === 'assignment-cc04' &&
    searchParams.get('line') === 'default' && searchParams.get('detail') === '1')
  await page.keyboard.press('Escape')
  await expect(page).toHaveURL(({ searchParams }) => searchParams.get('assignment') === 'assignment-cc04' &&
    searchParams.get('line') === 'default' && searchParams.get('card') === localCard.id && !searchParams.has('detail'))
  await expect(assignedDetail).toBeFocused()
  await tabs.getByRole('link', { name: '環境部署', exact: true }).click()
  await expect(page.getByRole('heading', { name: '環境部署' })).toBeVisible()
  expect(runtimeReads).toBe(0)
  await page.getByRole('combobox', { name: '部署目標', exact: true }).selectOption('dev')
  await expect(page).toHaveURL(/\/environments\?target=dev$/)
  await expect(page.getByText('部署已確認', { exact: true })).toBeVisible()
  await expect(page.getByText('組版阻塞', { exact: true })).toBeVisible()
  await expect(page.getByText(confirmed.artifactId, { exact: true })).toBeVisible()
  await page.getByText('查看版本工單', { exact: true }).click()
  await expect(page.locator('.deployed-ticket-list li')).toHaveCount(confirmed.cardIds.length)
  await expect(page.getByRole('link', { name: 'COM-243', exact: true })).toBeVisible()
  await expect(page.getByRole('link', { name: localCard.ticketKey!, exact: true })).toHaveCount(0)
  const deployment = page.getByRole('tabpanel', { name: '部署紀錄', exact: true })
  const environmentSettings = deployment.getByRole('button', { name: '環境設定', exact: true })
  await environmentSettings.click()
  const settingsDialog = page.getByRole('dialog', { name: '環境設定 · DEV', exact: true })
  await expect(settingsDialog.getByLabel('GitLab 環境')).toHaveValue('DEV')
  await page.keyboard.press('Escape')
  await expect(settingsDialog).toHaveCount(0)
  await expect(environmentSettings).toBeFocused()
  await expect(deployment.getByRole('link', { name: '發佈線的實體目標設定', exact: true }))
    .toHaveAttribute('href', `${prefix}${staffBase}/lines/settings?section=targets&target=dev`)
})

test('CC-AC06 手機由功能入口編輯 SIT 階段，刪除後保留實體目標', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  let data = lineView()
  data.lines.push({ id: 'internal', name: '內測', stages: [{ id: 'review', name: '收件', kind: 'tracking' }] })
  data.lines.push({ id: 'preview', name: '預覽', stages: [
    { id: 'verify', name: '預覽驗收', kind: 'deploy', targetId: 'sit' },
    { id: 'publish', name: '預覽發版', kind: 'release' },
  ] })
  data.releaseBatches.push({ id: 'preview-release', releaseKey: 'preview-1', position: 6,
    lineId: 'preview', stageId: 'verify', releaseStageId: 'publish' })
  data.assignments.push({ id: 'review-card', cardId: 'card-pay-124', lineId: 'default', stageId: 'dev', position: 0 })
  const requests: DeploymentLineSettings[] = []
  await mockApi(page, {
    'GET /workspaces': (route) => route.fulfill({ json: [{ id: 'commerce', name: '商務平台', canManageDeploymentTemplates: true }] }),
    'GET /boards/payments/lines': (route) => route.fulfill({ json: data }),
    'PUT /boards/payments/lines': (route) => {
      const input = route.request().postDataJSON() as DeploymentLineSettings
      requests.push(input)
      data = { ...data, revision: data.revision + 1, configRevision: data.configRevision + 1, lines: input.lines, targets: input.targets }
      return route.fulfill({ json: data })
    },
  })
  await signIn(page, prefix + base)
  await page.getByRole('button', { name: '功能選單', exact: true }).click()
  await page.getByRole('navigation', { name: '功能選單', exact: true })
    .getByRole('link', { name: '發佈線設定', exact: true }).click()
  await expect(page).toHaveURL(`${prefix}${base}/lines/settings`)
  await expect(page.getByRole('link', { name: '工作區樣板' })).toHaveAttribute('href', `${prefix}/workspaces/commerce/deployment-templates`)
  const remove = page.getByRole('button', { name: '刪除階段' })
  await expect(remove).toBeDisabled()
  await expect(remove).toHaveAccessibleDescription(/活動指派/)
  for (const stage of ['UAT', '正式發版']) {
    await page.getByRole('button', { name: `編輯階段 ${stage}`, exact: true }).click()
    await expect(remove).toBeDisabled()
    await expect(remove).toHaveAccessibleDescription(/發版批次/)
  }
  const line = page.getByRole('combobox', { name: '部署線', exact: true })
  await line.selectOption({ label: '預覽' })
  for (const stage of ['預覽驗收', '預覽發版']) {
    await page.getByRole('button', { name: `編輯階段 ${stage}`, exact: true }).click()
    await expect(remove).toBeDisabled()
    await expect(remove).toHaveAccessibleDescription(/發版批次/)
  }
  await line.selectOption({ label: '內測' })
  await expect(remove).toHaveAccessibleDescription(/至少保留一個階段/)
  await page.getByRole('button', { name: '新增階段' }).click()
  await page.getByLabel('階段識別碼').fill('cc04-sit')
  const name = page.getByLabel('階段名稱')
  await name.fill('驗證 SIT 目標')
  const node = page.getByRole('button', { name: '編輯階段 驗證 SIT 目標' })
  await expect(node).toHaveAccessibleDescription('僅追蹤工單')
  await page.getByLabel('階段用途').selectOption('deploy')
  await expect(node).toHaveAccessibleDescription('未綁定部署目標')
  await page.getByRole('combobox', { name: '部署目標', exact: true }).selectOption({ label: 'SIT' })
  await expect(node).toHaveAccessibleDescription('目標 · SIT')
  expect(await name.evaluate((input) => input.getBoundingClientRect().height)).toBe(40)
  expect(await line.evaluate((input) => input.getBoundingClientRect().height)).toBe(40)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)
  const save = page.getByRole('button', { name: '儲存部署線設定' })
  await save.click()
  await expect(page.getByText('已儲存部署線設定。')).toBeVisible()
  expect(requests[0].lines[1].stages.at(-1)).toEqual({ id: 'cc04-sit', kind: 'deploy', name: '驗證 SIT 目標', targetId: 'sit' })
  await remove.click()
  await expect(node).toHaveCount(0)
  await save.click()
  await expect(page.getByText('已儲存部署線設定。')).toBeVisible()
  expect(requests[1].lines[1].stages.map(({ id }) => id)).toEqual(['review'])
  expect(requests[1].targets).toEqual(requests[0].targets)
  await signIn(page, `${prefix}${base}/lines/settings?section=targets&target=sit`)
  await expect(page.getByRole('group', { name: 'SIT', exact: true }).getByLabel('GitLab 環境')).toHaveValue('SIT')
})

test('環境部署直達可重試，區分待核對與空目標', async ({ page }) => {
  let targetUnavailable = true
  let fullBoardReads = 0
  const boardPath = `/boards/${staff.id}`
  await mockApi(page, {
    'GET /workspaces/commerce/boards': (route) => route.fulfill({ json: [staff] }),
    [`GET ${boardPath}`]: (route) => {
      fullBoardReads++
      return route.fulfill({ status: 500, json: { code: 'unexpected_full_board_request' } })
    },
    [`GET ${boardPath}/lines`]: (route) =>
      route.fulfill({ json: { ...lineView(), boardId: staff.id, releaseBatches: [], assignments: [] } }),
    [`GET ${boardPath}/deployment-lines/targets/dev/runtime`]: (route) => {
      if (targetUnavailable) return route.fulfill({ status: 503, json: { message: '暫時無法讀取部署目標。' } })
      const runtime: TargetRuntime = { targetId: 'dev', targetEnvironment: 'DEV', state: 'unknown', queue: [],
        current: { ...confirmed, lineId: 'default', stageId: 'dev' } }
      return route.fulfill({ json: runtime })
    },
    [`GET ${boardPath}/deployment-lines/targets/sit/runtime`]: (route) =>
      route.fulfill({ json: { targetId: 'sit', targetEnvironment: 'SIT', state: 'empty', queue: [] } }),
  })
  await signIn(page, `${prefix}${staffBase}/environments?target=dev`)
  const error = page.getByRole('alert').filter({ hasText: '暫時無法讀取部署目標。' })
  await expect(error).toBeVisible()
  targetUnavailable = false
  await error.getByRole('button', { name: '重新載入' }).click()
  await expect(page.getByText('部署狀態待核對')).toBeVisible()
  await expect(page.getByRole('heading', { name: '最近確認版本' })).toBeVisible()
  await expect(page.getByRole('link', { name: `組版 #${confirmed.runId}` }))
    .toHaveAttribute('href', prefix + runUrl(staff.workspaceId, staff.id, confirmed.runId))
  await expect(page.getByText('現行版本', { exact: true })).toHaveCount(0)
  await page.getByRole('combobox', { name: '部署目標', exact: true }).selectOption('sit')
  await expect(page.getByText('尚無成功部署', { exact: true })).toBeVisible()
  const deployment = page.getByRole('tabpanel', { name: '部署紀錄', exact: true })
  await deployment.getByRole('link', { name: '發佈線的實體目標設定', exact: true }).click()
  await expect(page).toHaveURL(`${prefix}${staffBase}/lines/settings?section=targets&target=sit`)
  await expect(page.getByRole('group', { name: 'SIT', exact: true }).getByLabel('GitLab 環境')).toHaveValue('SIT')
  expect(fullBoardReads).toBe(0)
})
