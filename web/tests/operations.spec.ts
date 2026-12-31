import { expect, test } from '@playwright/test'
import type { Board, BoardConfiguration, ConnectBoard, PublishInput, PublishJob, Run } from '../src/contracts'
import type { DeploymentTopology } from '../src/deploymentLineContracts'
import { base, conflictRun, deploying, lineView, mockApi, signIn } from './fixtures'

const settings: BoardConfiguration = {
  connection: { id: 'connection-events', baseUrl: 'https://gitlab.example.test', credentialRef: 'env:GL_TOKEN' },
  baseBranch: 'stable',
  ticketBranchPattern: 'ticket/*',
  ticketKeyPattern: '([A-Z]+-[0-9]+)',
  scanIntervalSeconds: 300,
  debounceSeconds: 10,
  debounceMaxSeconds: 60,
  environments: { DEV: 'DEV', SIT: 'qa', UAT: 'UAT' },
}

test('接入服務時設定多個分支規則與自訂環境，建立後可繼續編輯', async ({ page }) => {
  const board = { ...deploying, id: 'events', name: '事件服務',
    repository: { ...deploying.repository, projectId: '290', path: 'commerce/events' } }
  let saved = false
  let topology: DeploymentTopology | undefined
  await mockApi(page, {
    'GET /workspaces/commerce/boards': (route) => route.fulfill({ json: saved ? [board] : [] }),
    'POST /workspaces/commerce/boards': async (route) => {
      const input = route.request().postDataJSON() as ConnectBoard
      expect(input.name).toBe('事件服務')
      expect(input.gitlab).toEqual({
        baseUrl: 'https://gitlab.example.test', projectId: '290', projectPath: 'commerce/events',
        credentialRef: 'env:GL_TOKEN', webhookSecretRef: 'env:GL_WEBHOOK',
      })
      expect(input.settings?.ticketBranchPatterns).toEqual(['ticket/*', 'hotfix/*'])
      expect(input.settings?.environments?.UAT).toBe('UAT')
      expect(input.topology?.targets.map(({ environment }) => environment)).toEqual(['DEV', 'UAT', 'staging/blue'])
      expect(input.topology?.lines[0].stages.map(({ name }) => name)).toEqual(['DEV', 'UAT', '灰度驗證', '正式發版'])
      topology = input.topology
      saved = true
      await route.fulfill({ status: 201, json: board })
    },
    'GET /boards/events': (route) => route.fulfill({ json: board }),
    'GET /boards/events/lines': (route) => route.fulfill({ json: { ...lineView(board), ...topology, assignments: [] } }),
    'GET /boards/events/runs/summary': (route) => route.fulfill({ json: { boardId: board.id, lists: [] } }),
    'GET /boards/events/settings': (route) => route.fulfill({ json: { ...settings, ticketBranchPatterns: ['ticket/*', 'hotfix/*'] } }),
    'PATCH /boards/events/settings': async (route) => {
      const body = route.request().postDataJSON()
      const { connection, ticketBranchPattern, environments, ...patch } = settings
      expect(body).toEqual({ ...patch, ticketBranchPatterns: ['ticket/*', 'incident/*'] })
      await route.fulfill({ json: { ...settings, ...body } })
    },
    'POST /boards/events/environments/UAT/reconcile': async (route) => {
      expect(route.request().postData()).toBeNull()
      await route.fulfill({ status: 202 })
    },
  })
  await page.goto('/workspaces/commerce/boards/new')
  await page.getByLabel('開發管理員 Token').fill('wrong-token')
  await page.getByRole('button', { name: '登入', exact: true }).click()
  await expect(page.getByText('Token 無效，或開發管理員尚未啟用。')).toBeVisible()
  await page.getByLabel('開發管理員 Token').fill('browser-test-token')
  await page.getByRole('button', { name: '登入', exact: true }).click()
  await page.getByLabel('看板名稱').fill('事件服務')
  await page.getByLabel('GitLab 實例').fill('https://gitlab.example.test')
  await page.getByLabel('GitLab Project ID').fill('290')
  await page.getByLabel('GitLab 專案路徑').fill('commerce/events')
  await page.getByLabel('憑證參照').fill('env:GL_TOKEN')
  await page.getByLabel('Webhook 驗證參照').fill('env:GL_WEBHOOK')
  const rules = page.getByRole('group', { name: '分支比對規則' })
  await rules.getByRole('button', { name: '新增規則' }).press('Enter')
  await expect(rules.getByLabel('規則 2', { exact: true })).toBeFocused()
  await rules.getByLabel('規則 2', { exact: true }).fill('hotfix/*')
  const mapping = page.getByRole('group', { name: 'GitLab 環境映射' })
  await mapping.getByRole('button', { name: '移除環境 2' }).click()
  await expect(mapping.getByRole('button', { name: '新增環境' })).toBeFocused()
  await mapping.getByRole('button', { name: '新增環境' }).click()
  await expect(mapping.getByLabel('階段名稱').last()).toBeFocused()
  await mapping.getByLabel('階段名稱').last().fill('灰度驗證')
  await mapping.getByLabel('GitLab 環境').last().fill('staging/blue')
  await page.setViewportSize({ width: 390, height: 844 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)
  await page.getByRole('button', { name: '接入並建立看板' }).click()
  await expect(page.getByRole('heading', { name: '事件服務' })).toBeVisible()
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.getByRole('link', { name: '接入設定' }).click()
  await expect(page.getByLabel('基底分支')).toHaveValue('stable')
  await expect(page.getByText('/api/v1/hooks/gitlab/connection-events')).toBeVisible()
  await expect(rules.getByLabel('規則 2', { exact: true })).toHaveValue('hotfix/*')
  await rules.getByLabel('規則 2', { exact: true }).fill('incident/*')
  await expect(page.getByText('staging/blue', { exact: true })).toBeVisible()
  await expect(rules.getByLabel('規則 2', { exact: true })).toHaveValue('incident/*')
  await page.getByRole('button', { name: '儲存設定' }).click()
  const saveStatus = page.getByRole('status').filter({ hasText: '已儲存接入設定。' })
  await expect(saveStatus).toBeVisible()
  await expect(page.getByText('已儲存接入設定。', { exact: true })).toBeInViewport({ ratio: 1 })
  await expect(saveStatus).toHaveCount(0)
  await page.getByText('核對環境部署').click()
  await page.getByRole('button', { name: '核對 UAT' }).click()
  await expect(page.getByText('已送出 UAT 核對要求。')).toBeVisible()
  await page.getByRole('link', { name: '編輯部署目標' }).click()
  await expect(page).toHaveURL(/\/lines\/settings\?section=targets$/)
  await page.getByRole('button', { name: '更多功能', exact: true }).click()
  await page.getByRole('navigation', { name: '更多功能', exact: true })
    .getByRole('button', { name: '登出', exact: true }).click()
  await expect(page.getByRole('heading', { name: '登入工作區' })).toBeVisible()
  await expect(page.getByText('/api/v1/hooks/gitlab/connection-events')).toHaveCount(0)
})

const version = deploying.environments.UAT!.current!
const readyBoard: Board = {
  ...deploying,
  environments: {
    ...deploying.environments,
    UAT: { state: 'confirmed', current: version, lastSuccessful: version, active: null, queue: [] },
  },
}
const releaseRun: Run = {
  ...conflictRun, id: version.runId, listId: version.listId, releaseKey: version.releaseKey, status: 'succeeded',
  candidateSha: version.sha, snapshot: { ...conflictRun.snapshot, listRevision: deploying.lists[3].revision },
  deployments: [{ operationId: 'uat-3', status: 'succeeded', startedAt: version.deployedAt, evidence: version }],
}
const candidate = { runId: version.runId, artifactId: version.artifactId }
const legacyCandidates = {
  boardId: deploying.id, releaseListId: version.listId, listRevision: deploying.lists[3].revision,
  candidates: [{ ...candidate, sha: version.sha }],
}
const publishPath = `${base}/releases/release-a`

test('批次封存後看板尚未更新時，候選 404 不顯示為錯誤', async ({ page }) => {
  let archived = false
  let work: PublishJob = { ...candidate, id: 'job-3', releaseListId: 'release-a', boardId: 'payments', status: 'publishing' }
  await page.clock.install()
  await mockApi(page, {
    'GET /boards/payments': (route) => route.fulfill({ json: readyBoard }),
    'GET /releases/release-a/legacy-candidates': (route) => route.fulfill(archived
      ? { status: 404, json: { code: 'not_found' } } : { json: legacyCandidates }),
    'GET /publishes/job-3': (route) => route.fulfill({ json: work }),
  })
  await signIn(page, `${publishPath}?publish=job-3`)
  await expect(page.getByText('發版處理中')).toBeVisible()
  await expect(page.getByRole('button', { name: '申請正式發版' })).toBeVisible()

  const missing = page.getByText('找不到此資料，或你的身分無法存取。')
  archived = true
  await page.clock.runFor(5_000)
  await expect(page.getByText('確認發版結果…')).toBeVisible()
  await expect(missing).toHaveCount(0)

  work = { ...work, status: 'succeeded', archiveId: 'archive-3' }
  await page.clock.runFor(5_000)
  await expect(page.getByText('發版完成')).toBeVisible()
  await expect(page.getByRole('link', { name: '查看封存快照' })).toBeVisible()
  await expect(page.getByRole('heading', { name: '正式發版', exact: true })).toHaveCount(0)
  await expect(missing).toHaveCount(0)
})

test('GitLab 明確拒絕後可續作同批發版，待核對時顯示 pipeline 並等待封存', async ({ page }) => {
  test.setTimeout(60_000)
  const payloads: PublishInput[] = []
  let work: PublishJob = { ...candidate, id: 'job-3', releaseListId: 'release-a', boardId: 'payments', status: 'queued' }
  let board = readyBoard
  await page.clock.install()
  await mockApi(page, {
    'GET /boards/payments': (route) => route.fulfill({ json: board }),
    'GET /releases/release-a/legacy-candidates': (route) => route.fulfill({ json: legacyCandidates }),
    'POST /releases/release-a/approvals': async (route) => {
      expect(route.request().postDataJSON()).toEqual(candidate)
      await route.fulfill({
        status: 201, json: { ...candidate, id: 'approval-3', actorId: 'tester', sha: version.sha, approvedAt: version.deployedAt },
      })
    },
    'POST /releases/release-a/publish': async (route) => {
      payloads.push(route.request().postDataJSON() as PublishInput)
      if (payloads.length === 2) {
        work = { ...work, status: 'publishing', code: 'production_lookup_pending',
          reason: '已找到正式 pipeline，等待核對部署環境、候選 SHA 與產物。',
          pipeline: { id: '82', url: 'https://gitlab.example.test/pipelines/82' } }
      }
      await route.fulfill({ status: 202, json: work })
    },
    'GET /publishes/job-3': (route) => route.fulfill({ json: work }),
  })
  await signIn(page, publishPath)
  await page.getByRole('button', { name: '核准 UAT 現行候選' }).click()
  await page.getByRole('dialog').getByRole('button', { name: '核准 UAT' }).click()
  await expect(page.getByText('已記錄組版 #3 的 UAT 核准。')).toBeVisible()
  await page.getByRole('button', { name: '申請正式發版' }).click()
  await page.getByRole('dialog').getByRole('button', { name: '確認正式發版' }).click()
  await expect(page.getByText('發版排隊中')).toBeVisible()
  work = { ...work, status: 'retryable', mainSha: version.sha, approvalId: 'approval-3',
    code: 'production_dispatch_rejected', reason: 'GitLab 回報：CI 的 workflow 規則阻止建立 pipeline。請修正 CI 設定後續作同一批發版。' }
  await page.clock.fastForward(5_200)
  await expect(page.getByText('可續作發版')).toBeVisible()
  await expect(page.getByText('請修正 CI 設定', { exact: false })).toBeVisible()
  await page.getByRole('button', { name: '續作同一批發版' }).click()
  await page.getByRole('dialog').getByRole('button', { name: '續作發版', exact: true }).click()
  await expect(page.getByText('正式部署待核對')).toBeVisible()
  await expect(page.getByText('等待核對部署環境、候選 SHA 與產物', { exact: false })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Pipeline #82' })).toHaveAttribute('href', 'https://gitlab.example.test/pipelines/82')
  await expect(page.getByRole('button', { name: '續作同一批發版' })).toHaveCount(0)
  work = { ...work, status: 'succeeded', code: undefined, reason: undefined, archiveId: 'archive-3' }
  board = { ...board, lists: board.lists.filter(({ id }) => id !== 'release-a') }
  await page.clock.fastForward(5_200)
  await expect(page.getByText('發版完成')).toBeVisible()
  await expect(page.getByRole('link', { name: '查看封存快照' })).toHaveAttribute('href', `${base}/archives?archive=archive-3`)
  expect(payloads).toEqual([
    { ...candidate, approvalId: 'approval-3' },
    { ...candidate, approvalId: 'approval-3' },
  ])
  await signIn(page, `${publishPath}?publish=job-3`)
  await expect(page.getByText('發版完成')).toBeVisible()
})

test('main 漂移回應提示重驗，禁止再次送出同一候選', async ({ page }) => {
  await mockApi(page, {
    'GET /boards/payments': (route) => route.fulfill({ json: readyBoard }),
    'GET /releases/release-a/legacy-candidates': (route) => route.fulfill({ json: legacyCandidates }),
    'POST /releases/release-a/publish': (route) => route.fulfill({ status: 409, json: { code: 'main_changed' } }),
  })
  await signIn(page, publishPath)
  await page.getByRole('button', { name: '申請正式發版' }).click()
  await page.getByRole('dialog').getByRole('button', { name: '確認正式發版' }).click()
  await expect(page.getByText('main 基底已變動。請重組版、部署 UAT，再重新核准 UAT。')).toBeVisible()
  await expect(page.getByRole('dialog').getByRole('button', { name: '確認正式發版' })).toBeDisabled()
  await page.getByRole('button', { name: '取消' }).click()
  await expect(page.getByRole('button', { name: '申請正式發版' })).toHaveCount(0)
})

test('已部署但固定分支待同步時，接受空 202 並保留部署證據', async ({ page }) => {
  const run = { ...releaseRun, status: 'ref_sync_pending' } satisfies Run
  await mockApi(page, {
    'GET /boards/payments/deployment-lines/runs/3': (route) => route.fulfill({ json: run }),
    'POST /boards/payments/deployment-lines/runs/3/retry': async (route) => {
      expect(route.request().postData()).toBeNull()
      await route.fulfill({ status: 202 })
    },
  })
  await signIn(page, `${base}/runs/3`)
  await expect(page.getByText('已部署，分支待同步')).toBeVisible()
  await expect(page.getByText(version.artifactId)).toBeVisible()
  await page.getByRole('button', { name: '補同步固定分支' }).click()
  await expect(page.getByText('已提交處理要求。')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Pipeline #802' })).toBeVisible()
})

test('正式部署確定失敗時填寫原因後可放棄，放棄後不提供續作', async ({ page }) => {
  let work: PublishJob = { ...candidate, id: 'job-3', releaseListId: 'release-a', boardId: 'payments',
    status: 'retryable', abandonable: true, mainSha: version.sha, code: 'production_failed' }
  let sent: unknown
  await mockApi(page, {
    'GET /boards/payments': (route) => route.fulfill({ json: readyBoard }),
    'GET /releases/release-a/legacy-candidates': (route) => route.fulfill({ json: legacyCandidates }),
    'GET /publishes/job-3': (route) => route.fulfill({ json: work }),
    'POST /publishes/job-3/abandon': (route) => {
      sent = route.request().postDataJSON()
      work = { ...work, status: 'abandoned', abandonable: undefined }
      return route.fulfill({ json: work })
    },
  })
  await signIn(page, `${publishPath}?publish=job-3`)
  await page.getByRole('button', { name: '放棄正式部署' }).click()
  const confirm = page.getByRole('dialog').getByRole('button', { name: '確認放棄' })
  await expect(confirm).toBeDisabled()
  await page.getByRole('dialog').getByLabel('放棄原因').fill('CI 持續失敗')
  await confirm.click()
  await expect(page.getByText('已放棄正式部署')).toBeVisible()
  await expect(page.getByRole('button', { name: '續作同一批發版' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: '放棄正式部署' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: '申請正式發版' })).toHaveCount(0)
  expect(sent).toEqual({ reason: 'CI 持續失敗' })
})

test('發版頁提示相關服務尚未到 UAT，且不阻擋發版', async ({ page }) => {
  await mockApi(page, {
    'GET /boards/payments': (route) => route.fulfill({ json: readyBoard }),
    'GET /releases/release-a/legacy-candidates': (route) => route.fulfill({ json: legacyCandidates }),
    'GET /releases/release-a/related-services': (route) => route.fulfill({ json: { items: [
      { ticketKey: 'PAY-1', boardId: 'orders', boardName: '訂單服務', highestEnvironment: 'UAT', state: 'deployed' },
      { ticketKey: 'PAY-1', boardId: 'notify', boardName: '通知服務', highestEnvironment: 'DEV', state: 'deployed' },
    ] } }),
  })
  await signIn(page, publishPath)
  const related = page.getByRole('region', { name: '相關服務' })
  await expect(related.getByText('有 1 項相關服務尚未確認到 UAT 或正式環境。')).toBeVisible()
  await expect(related.getByRole('listitem').filter({ hasText: '通知服務' })).toContainText('最高已確認環境 DEV（未到 UAT）')
  await expect(related.getByRole('listitem').filter({ hasText: '訂單服務' })).not.toContainText('未到 UAT')
  await expect(page.getByRole('button', { name: '申請正式發版' })).toBeEnabled()
})
