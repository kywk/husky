import { expect, test } from '@playwright/test'
import type { Card } from '../src/contracts'
import type { AssignmentChange, DeploymentLineSettings, TargetRuntime } from '../src/deploymentLineContracts'
import { base, deploying, lineView, mockApi, signIn } from './fixtures'
import { expectVisibleTextInNames } from './accessibility'

const card: Card = { ...deploying.lists[3].cards[0], id: 'card-100', ticketKey: 'PAY-100', branchRef: 'refs/heads/ticket/PAY-100' }
const source = { ...deploying, lists: deploying.lists.map((list) => list.kind === 'local' ? { ...list, cards: [card] } : list) }

test('部署線共用 local，批次指派與拖曳各自生效，目標可觀察跨線來源', async ({ page }) => {
  let board = source
  let data = lineView(source)
  data.lines.push({ id: 'internal', name: '內測', stages: [
    { id: 'qa', name: 'QA', kind: 'deploy', targetId: 'uat' },
    { id: 'staging', name: 'Staging', kind: 'deploy', targetId: 'staging' },
    { id: 'send', name: '內測發版', kind: 'release' },
  ] })
  data.targets.push({ id: 'staging', name: '獨立 Staging', environment: 'staging' })
  const runtime: TargetRuntime = {
    targetId: 'uat', targetEnvironment: 'UAT', state: 'deploying',
    current: { ...deploying.environments.UAT!.current!, lineId: 'default', stageId: 'uat', routing: {
      controller: 'gateway', receiptId: 'route-proof', observedAt: card.updatedAt, weightBps: 1250,
    } },
    active: { runId: '10', lineId: 'internal', stageId: 'qa', status: 'deploying' },
    latest: { runId: '12', lineId: 'internal', stageId: 'qa', status: 'failed', reason: '部署腳本失敗' },
    queue: [{ lineId: 'default', stageId: 'uat', status: 'queued', readyAt: card.updatedAt }],
  }
  const releaseScope = { lineId: 'internal', stageId: 'qa', releaseStageId: 'send' }
  const releaseBinding = { ...releaseScope, configRevision: data.configRevision, targetId: 'uat', verificationEnvironment: 'UAT' }
  const candidate = { runId: '15', artifactId: 'internal-qa-15', sha: '9'.repeat(40) }
  const requests: AssignmentChange[] = []
  await mockApi(page, {
    'GET /boards/payments': (route) => route.fulfill({ json: board }),
    'GET /boards/payments/lines': (route) => route.fulfill({ json: data }),
    'GET /boards/payments/deployment-lines/targets/uat/runtime': (route) => route.fulfill({ json: runtime }),
    'PATCH /boards/payments/lines/assignments': async (route) => {
      const update = route.request().postDataJSON() as AssignmentChange
      requests.push(update)
      const assignments = data.assignments.filter((item) => update.operation !== 'move' || item.id !== update.assignmentId)
      data = { ...data, revision: data.revision + 1, assignments: [
        ...assignments,
        ...update.destinations.map((destination, index) => ({
          ...destination, cardId: update.cardId, position: 1,
          id: update.operation === 'add' ? `placement-${index}` : update.assignmentId,
        })),
      ] }
      await route.fulfill({ json: data })
    },
    'POST /boards/payments/releases': async (route) => {
      expect(route.request().postDataJSON()).toEqual({
        releaseKey: 'internal-20261230', ...releaseScope, expectedRevision: 6,
      })
      data = { ...data, revision: data.revision + 1, releaseBatches: [...data.releaseBatches, {
        id: 'release-internal', releaseKey: 'internal-20261230', ...releaseScope, position: 5,
      }] }
      board = { ...board, revision: board.revision + 1, lists: [...board.lists, {
        id: 'release-internal', kind: 'release', releaseKey: 'internal-20261230', revision: 1, cards: [], releaseScope,
      }] }
      await route.fulfill({ status: 201, json: board })
    },
    'GET /releases/release-internal/candidates': (route) => route.fulfill({ json: {
      boardId: board.id, releaseListId: 'release-internal', current: candidate, candidates: [candidate],
      batch: releaseBinding,
    } }),
    'POST /releases/release-internal/approvals': async (route) => {
      expect(route.request().postDataJSON()).toEqual({ runId: candidate.runId, artifactId: candidate.artifactId })
      await route.fulfill({ status: 201, json: {
        ...candidate, id: 'approval-15', boardId: board.id, releaseListId: 'release-internal',
        releaseKey: 'internal-20261230', actorId: 'tester', approvedAt: card.updatedAt, batch: releaseBinding,
      } })
    },
  })
  await signIn(page)
  const local = page.getByRole('region', { name: 'local', exact: true })
  const internal = page.getByRole('tab', { name: '內測' })
  await page.getByRole('tab', { name: '預設' }).focus()
  await page.keyboard.press('ArrowRight')
  await expect(internal).toBeFocused()
  await expect(internal).toHaveAttribute('aria-selected', 'true')
  await expect(local.getByText('PAY-100', { exact: true })).toBeVisible()
  await local.getByRole('button', { name: '同時發佈 PAY-100 到多個欄位' }).click()
  const add = page.getByRole('dialog', { name: '同時發佈到…' })
  await add.getByRole('checkbox', { name: 'release/20261205' }).check()
  await add.getByRole('checkbox', { name: 'QA', exact: true }).check()
  await add.getByRole('button', { name: '新增 2 筆指派' }).click()
  const qa = page.getByRole('region', { name: 'QA', exact: true })
  const staging = page.getByRole('region', { name: 'Staging', exact: true })
  await expect(qa.getByText('PAY-100', { exact: true })).toBeVisible()
  await expect(local.getByText('PAY-100', { exact: true })).toHaveCount(0)
  expect(requests[0]).toEqual({ expectedRevision: 4, operation: 'add', cardId: card.id, destinations: [
    { lineId: 'default', stageId: 'uat', releaseListId: 'release-a' }, { lineId: 'internal', stageId: 'qa' },
  ] })

  await expectVisibleTextInNames(page)
  await qa.getByRole('button', { name: 'UAT，查看 QA 的部署目標' }).click()
  const target = page.getByRole('dialog', { name: 'UAT 部署資訊' })
  await expect(target.getByText('payments-build-802')).toBeVisible()
  await expect(target.getByText('內測 / QA').first()).toBeVisible()
  await expect(target.getByText('部署腳本失敗')).toBeVisible()
  await expect(target.getByText('12.5%', { exact: true })).toBeVisible()
  await expect(target.getByText('等待執行')).toBeVisible()
  await page.keyboard.press('Escape')

  await qa.getByText('PAY-100', { exact: true }).dragTo(staging)
  await expect(staging.getByText('PAY-100', { exact: true })).toBeVisible()
  await page.getByRole('tab', { name: '預設' }).click()
  await expect(page.getByRole('region', { name: 'release/20261205', exact: true }).getByText('PAY-100', { exact: true })).toBeVisible()
  expect(requests[1]).toEqual({ expectedRevision: 5, operation: 'move', assignmentId: 'placement-1', cardId: card.id,
    destinations: [{ lineId: 'internal', stageId: 'staging' }] })

  await internal.click()
  await page.getByRole('button', { name: '新增 release' }).click()
  const create = page.getByRole('dialog', { name: '新增 release' })
  await create.getByLabel('Release 識別碼').fill('internal-20261230')
  await create.getByLabel('驗收階段').selectOption('qa')
  await create.getByRole('button', { name: '建立 release' }).click()
  const batch = page.getByRole('region', { name: 'release/internal-20261230', exact: true })
  await expect(batch.getByRole('link', { name: '管理 release/internal-20261230' })).toHaveAttribute('href', `${base}/releases/release-internal`)
  await page.getByRole('tab', { name: '預設' }).click()
  await expect(batch).toHaveCount(0)
  await internal.click()
  await batch.getByRole('link', { name: '管理 release/internal-20261230' }).click()
  const approval = page.getByRole('region', { name: '驗收核准' })
  await expect(approval.getByText('UAT', { exact: true })).toBeVisible()
  await approval.getByRole('button', { name: '核准現行驗收候選' }).click()
  await page.getByRole('dialog', { name: '核准驗收' }).getByRole('button', { name: '核准驗收' }).click()
  await expect(page.getByText('已記錄組版 #15 的驗收核准。')).toBeVisible()
})

test('部署線設定保留草稿直到重讀，可新增線、實體目標與組版來源', async ({ page }) => {
  let data = lineView()
  const requests: DeploymentLineSettings[] = []
  await mockApi(page, {
    'GET /boards/payments/lines': (route) => route.fulfill({ json: data }),
    'GET /boards/payments/settings': (route) => route.fulfill({ json: { baseBranch: 'main' } }),
    'PUT /boards/payments/lines': async (route) => {
      const request = route.request().postDataJSON() as DeploymentLineSettings
      requests.push(request)
      if (requests.length === 1) {
        data = { ...data, revision: 5, configRevision: 2, lines: [{ ...data.lines[0], name: '正式' }] }
        await route.fulfill({ status: 409, json: { code: 'revision_conflict', currentRevision: 5 } })
        return
      }
      data = { ...data, revision: data.revision + 1, configRevision: data.configRevision + 1, lines: request.lines, targets: request.targets }
      await route.fulfill({ json: data })
    },
  })
  await signIn(page, `${base}/lines/settings`)
  await expect(page.getByRole('heading', { level: 1, name: '發佈線設定' })).toBeVisible()
  await page.getByRole('button', { name: '編輯階段 UAT' }).click()
  await expectVisibleTextInNames(page)
  const track = page.getByRole('list', { name: '階段晉級順序' })
  await page.getByRole('button', { name: '提前', exact: true }).click()
  await expect(track.getByRole('button').nth(1)).toHaveAccessibleName('編輯階段 UAT，目標 · UAT')
  await page.getByRole('button', { name: '延後', exact: true }).click()
  await expect(page.getByRole('button', { name: '刪除階段' })).toBeDisabled()
  await page.getByLabel('部署線名稱').fill('我的草稿')
  const save = page.getByRole('button', { name: '儲存部署線設定' })
  await save.click()
  await expect(page.getByText('看板上的部署線或指派已有更新。草稿仍在，請載入最新設定後重新編輯。')).toBeVisible()
  await expect(page.getByLabel('部署線名稱')).toHaveValue('我的草稿')
  await expect(save).toBeDisabled()
  expect(requests[0].expectedRevision).toBe(4)
  await page.getByRole('button', { name: '載入最新設定並捨棄草稿' }).click()
  await expect(page.getByLabel('部署線名稱')).toHaveValue('正式')

  await page.getByRole('button', { name: '實體目標', exact: true }).click()
  await page.getByRole('button', { name: '新增目標' }).click()
  const newTarget = page.getByRole('dialog', { name: /新部署目標/ })
  await newTarget.getByLabel('目標識別碼').fill('staging')
  await newTarget.getByLabel('GitLab 環境').fill('staging/internal')
  await newTarget.getByLabel('成功部署分支').fill('deploy/staging')
  await newTarget.getByLabel('環境顯示名稱').fill('Internal Staging')
  await page.getByRole('button', { name: '套用至部署線草稿' }).click()
  await page.getByRole('button', { name: '部署流程', exact: true }).click()
  await page.getByRole('button', { name: '新增部署線' }).click()
  const newLine = page.getByRole('group', { name: '新部署線', exact: true })
  await newLine.getByLabel('部署線名稱').fill('內測')
  const line = page.getByRole('group', { name: '內測', exact: true })
  await line.getByLabel('部署線識別碼').fill('internal')
  await line.getByLabel('階段識別碼').fill('staging')
  await line.getByLabel('階段名稱').fill('Staging')
  await line.getByLabel('階段用途').selectOption('deploy')
  await line.getByRole('combobox', { name: '部署目標' }).selectOption({ label: 'Internal Staging' })
  await line.getByLabel('組版來源').selectOption({ label: 'Internal Staging' })
  await save.click()
  await expect(page.getByText('組版來源形成循環。')).toBeVisible()
  expect(requests).toHaveLength(1)
  await line.getByLabel('組版來源').selectOption({ label: 'UAT' })
  await save.click()
  await expect(page.getByText('已儲存部署線設定。')).toBeVisible()
  expect(requests[1].expectedRevision).toBe(5)
  expect(requests[1].lines[1]).toEqual({ id: 'internal', name: '內測', stages: [
    { id: 'staging', name: 'Staging', kind: 'deploy', targetId: 'staging', upstreamTargetId: 'uat' },
  ] })
  expect(requests[1].targets.at(-1)).toEqual({
    id: 'staging', name: 'Internal Staging', environment: 'staging/internal', successBranch: 'deploy/staging',
  })
  await signIn(page, `${base}/lines/settings`)
  await page.getByRole('combobox', { name: '部署線', exact: true }).selectOption({ label: '內測' })
  await page.getByRole('button', { name: '編輯此部署目標' }).click()
  await page.getByRole('button', { name: '部署目標設定' }).click()
  const savedBranch = page.getByRole('dialog').getByLabel('成功部署分支')
  await expect(savedBranch).toHaveValue('deploy/staging')
  await savedBranch.clear()
  await page.getByRole('button', { name: '套用至部署線草稿' }).click()
  await save.click()
  await expect(page.getByText('已儲存部署線設定。')).toBeVisible()
  expect(requests[2].targets.at(-1)).not.toHaveProperty('successBranch')
})

test('逐字輸入新目標 dev2 會保留既有 dev 的部署及組版來源', async ({ page }) => {
  let data = lineView()
  const stages = data.lines[0].stages
  stages[0] = { ...stages[0], upstreamTargetId: undefined }
  stages[1] = { ...stages[1], upstreamTargetId: 'dev' }
  const requests: DeploymentLineSettings[] = []
  await mockApi(page, {
    'GET /boards/payments/lines': (route) => route.fulfill({ json: data }),
    'GET /boards/payments/settings': (route) => route.fulfill({ json: { baseBranch: 'main' } }),
    'PUT /boards/payments/lines': async (route) => {
      const input = route.request().postDataJSON() as DeploymentLineSettings
      requests.push(input)
      data = { ...data, revision: data.revision + 1, configRevision: data.configRevision + 1,
        lines: input.lines, targets: input.targets }
      await route.fulfill({ json: data })
    },
  })
  await signIn(page, `${base}/lines/settings`)
  await page.getByRole('button', { name: '實體目標', exact: true }).click()
  await page.getByRole('button', { name: '新增目標' }).click()
  const target = page.getByRole('dialog', { name: /新部署目標/ })
  await target.getByLabel('目標識別碼').pressSequentially('dev2')
  await target.getByLabel('GitLab 環境').fill('dev2')
  await target.getByLabel('環境顯示名稱').fill('第二套 DEV')
  await page.getByRole('button', { name: '套用至部署線草稿' }).click()
  await page.getByRole('button', { name: '儲存部署線設定' }).click()
  await expect(page.getByText('已儲存部署線設定。')).toBeVisible()
  expect(requests[0].lines[0].stages[0].targetId).toBe('dev')
  expect(requests[0].lines[0].stages[1].upstreamTargetId).toBe('dev')
  expect(requests[0].targets.at(-1)).toEqual({ id: 'dev2', name: '第二套 DEV', environment: 'dev2' })
})
