import { expect, test } from '@playwright/test'
import type { BoardConfiguration, Run } from '../src/contracts'
import type { DeploymentLineSettings, TargetRuntime } from '../src/deploymentLineContracts'
import { loadControlCenterCC01 } from './control-center-fixture'
import { base, conflictRun, deploying, lineView, mockApi, signIn } from './fixtures'

const apiBoard = '/boards/payments'
const prefix = process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1' ? '/husky' : ''
const settings: BoardConfiguration = {
  baseBranch: 'stable', ticketBranchPattern: 'ticket/*', ticketKeyPattern: '([A-Z]+-[0-9]+)',
  scanIntervalSeconds: 300, debounceSeconds: 10, debounceMaxSeconds: 60,
  environments: { DEV: 'DEV', SIT: 'SIT', UAT: 'UAT' }, productionEnvironment: 'production',
  connection: { id: 'fixture', baseUrl: 'https://gitlab.example.test', credentialRef: '' },
}
const cms = loadControlCenterCC01().workspaces[0].boards[0]

function targetLines() {
  const data = lineView()
  data.lines[0].stages[3].targetId = 'prod'
  data.targets.push({ id: 'prod', name: '正式', environment: 'production' })
  return data
}

test('看板欄位和環境部署共用 SIT 設定、附件、Webhook 與組版歷史', async ({ page }, testInfo) => {
  let data = targetLines()
  let saved: DeploymentLineSettings | undefined
  let artifactReads = 0
  let webhookReads = 0
  const historyCursors: (string | null)[] = []
  const cursor = 'next+page'
  const version = cms.targets.find(({ id }) => id === 'sit')!.current!
  const runtime: TargetRuntime = {
    targetId: 'sit', targetEnvironment: 'SIT', state: 'confirmed', queue: [],
    current: { ...version, lineId: 'default', stageId: 'sit' },
  }
  await mockApi(page, {
    [`GET ${apiBoard}/lines`]: (route) => route.fulfill({ json: data }),
    [`GET ${apiBoard}/settings`]: (route) => route.fulfill({ json: settings }),
    [`GET ${apiBoard}/deployment-lines/targets/sit/runtime`]: (route) => route.fulfill({ json: runtime }),
    [`GET ${apiBoard}/runs/${version.runId}/artifacts`]: (route) => {
      artifactReads++
      expect(new URL(route.request().url()).searchParams.get('targetId')).toBe('sit')
      return route.fulfill({ json: { boardId: deploying.id, runId: version.runId, items: [] } })
    },
    [`GET ${apiBoard}/deployment-lines/targets/sit/webhooks`]: (route) => {
      webhookReads++
      return route.fulfill({ json: { boardId: deploying.id, targetId: 'sit', items: [] } })
    },
    [`PUT ${apiBoard}/lines`]: (route) => {
      saved = route.request().postDataJSON() as DeploymentLineSettings
      data = { ...data, lines: saved.lines, targets: saved.targets, revision: data.revision + 1, configRevision: data.configRevision + 1 }
      return route.fulfill({ json: data })
    },
    [`GET ${apiBoard}/runs/history`]: (route) => {
      const params = new URL(route.request().url()).searchParams
      expect(params.get('targetId')).toBe('sit')
      const requestedCursor = params.get('cursor')
      historyCursors.push(requestedCursor)
      return route.fulfill({ json: {
        boardId: deploying.id,
        items: [{
          id: requestedCursor ? 'older-sit-run' : version.runId, candidateSha: version.sha, status: 'succeeded',
          createdAt: version.deployedAt, environment: 'SIT', lineId: 'default', stageId: 'sit',
          targetId: 'sit', targetEnvironment: 'SIT',
        }],
        nextCursor: requestedCursor ? undefined : cursor,
      } })
    },
  })
  await signIn(page, prefix + base)
  const columnSettings = page.getByRole('button', { name: 'SIT 欄位設定' })
  await columnSettings.click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('tab')).toHaveText(['環境與 CI/CD', '產物下載', '外部 Webhook'])
  await expect(dialog.locator('[role="tab"] svg')).toHaveCount(3)
  await dialog.getByLabel('環境顯示名稱').fill('SIT 整合測試')
  const environment = dialog.getByLabel('GitLab 環境')
  await expect(environment).toHaveValue('SIT')
  for (const label of ['GitLab 環境', '成功部署分支', '觸發時機']) {
    expect((await dialog.getByLabel(label).boundingBox())?.height).toBe(40)
  }
  await dialog.getByLabel('成功部署分支').fill('deploy/sit')
  await dialog.getByLabel('觸發時機').selectOption('manual')
  await dialog.getByLabel('部署 Job').fill('deploy: sit')
  await dialog.getByLabel('產物收集路徑').fill('dist/release.json\ndist/release.json\ndist/report.txt')
  await dialog.getByRole('button', { name: '儲存環境設定' }).click()
  await expect(dialog.getByText('已儲存環境設定')).toBeVisible()
  expect(saved?.expectedRevision).toBe(4)
  expect(saved?.targets.find(({ id }) => id === 'sit')).toEqual({
    id: 'sit', name: 'SIT 整合測試', environment: 'SIT', successBranch: 'deploy/sit',
    ci: { triggerMode: 'manual', deploymentJob: 'deploy: sit', artifactPaths: ['dist/release.json', 'dist/report.txt'] },
  })
  await page.screenshot({ path: testInfo.outputPath('desktop-settings.png') })
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(columnSettings).toBeFocused()

  await page.getByRole('link', { name: '環境部署', exact: true }).click()
  await page.getByRole('combobox', { name: '部署目標', exact: true }).selectOption('sit')
  await expect(page).toHaveURL(/\/environments\?target=sit$/)
  await expect(page.getByRole('link', { name: /Pipeline #1012/ })).toBeVisible()
  const environmentSettings = page.getByRole('button', { name: '環境設定', exact: true })
  await environmentSettings.click()
  await expect(dialog.getByLabel('部署 Job')).toHaveValue('deploy: sit')
  await expect(dialog.getByLabel('觸發時機')).toHaveValue('manual')
  await dialog.getByLabel('部署 Job').fill('draft')
  expect(artifactReads).toBe(0)
  expect(webhookReads).toBe(0)
  await page.getByRole('tab', { name: '產物下載' }).click()
  const artifacts = page.getByRole('tabpanel', { name: '產物下載' })
  await expect(artifacts.getByLabel('執行與版本')).toHaveValue(version.runId)
  await expect(artifacts.getByText('這次執行尚無可下載附件。')).toBeVisible()
  // 開發模式的 StrictMode 會重掛分頁並重送被取消的請求，此處只確認開啟後才讀取。
  expect(artifactReads).toBeGreaterThan(0)
  await page.getByRole('tab', { name: '外部 Webhook' }).click()
  await expect(page.getByRole('tabpanel', { name: '外部 Webhook' }).getByText('此目標尚未設定通知端點。')).toBeVisible()
  expect(webhookReads).toBeGreaterThan(0)
  await dialog.getByRole('tab', { name: '環境與 CI/CD' }).click()
  await expect(dialog.getByLabel('部署 Job')).toHaveValue('draft')
  await page.mouse.click(5, 5)
  await expect(dialog).toHaveCount(0)
  await expect(environmentSettings).toBeFocused()
  await page.getByRole('link', { name: '查看此目標的組版紀錄' }).click()
  await page.getByRole('link', { name: '下一頁' }).click()
  await expect(page.getByRole('link', { name: '#older-sit-run' })).toBeVisible()
  expect([...new Set(historyCursors)]).toEqual([null, cursor])
  await expect(page.getByRole('link', { name: '返回環境部署' })).toHaveAttribute('href', `${prefix}${base}/environments?target=sit`)
})

test('窄螢幕保留設定衝突草稿，正式與 LOCAL 各有適用入口', async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 390, height: 844 })
  let data = targetLines()
  await mockApi(page, {
    [`GET ${apiBoard}/lines`]: (route) => route.fulfill({ json: data }),
    [`GET ${apiBoard}/settings`]: (route) => route.fulfill({ json: settings }),
    [`PUT ${apiBoard}/lines`]: (route) => {
      const input = route.request().postDataJSON() as DeploymentLineSettings
      expect(input.expectedRevision).toBe(4)
      data = { ...data, revision: 5, configRevision: 2, targets: data.targets.map((target) => target.id === 'sit'
        ? { ...target, ci: { triggerMode: 'after_merge', deploymentJob: 'deploy_from_other_session', artifactPaths: [] } } : target) }
      return route.fulfill({ status: 409, json: { code: 'revision_conflict', currentRevision: 5 } })
    },
  })
  await signIn(page, `${prefix}${base}/environments?target=sit`)
  await page.getByRole('button', { name: '環境設定' }).click()
  const dialog = page.getByRole('dialog')
  const job = dialog.getByLabel('部署 Job')
  await dialog.getByLabel('產物收集路徑').fill('dist/release.json')
  await dialog.getByRole('button', { name: '儲存環境設定' }).click()
  await expect(dialog.getByRole('alert')).toContainText('請填寫部署 Job')
  await expect(job).toBeFocused()
  await job.fill('deploy_draft')
  await dialog.getByRole('button', { name: '儲存環境設定' }).click()
  await expect(dialog.getByRole('alert')).toContainText('設定已由其他操作更新')
  await expect(job).toHaveValue('deploy_draft')
  await dialog.getByRole('button', { name: '載入最新設定並捨棄草稿' }).click()
  await expect(job).toHaveValue('deploy_from_other_session')
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)
  const displayName = await dialog.getByLabel('環境顯示名稱').boundingBox()
  const gitlab = await dialog.getByLabel('GitLab 環境').boundingBox()
  expect(displayName?.x).toBe(gitlab?.x)
  expect(gitlab!.y).toBeGreaterThan(displayName!.y)
  await page.screenshot({ path: testInfo.outputPath('mobile-settings.png') })
  await page.keyboard.press('Escape')

  const targets = page.getByRole('combobox', { name: '部署目標', exact: true })
  await targets.selectOption('prod')
  await expect(page.getByRole('heading', { name: '正式發版批次' })).toBeVisible()
  await page.getByRole('button', { name: '環境設定' }).click()
  await expect(dialog.getByLabel('觸發時機')).toHaveValue('approval_only')
  await expect(dialog.getByLabel('觸發時機').getByRole('option')).toHaveCount(1)
  await expect(dialog.getByLabel('成功部署分支')).toHaveValue('stable')
  await expect(dialog.getByLabel('成功部署分支')).not.toBeEditable()
  await page.keyboard.press('Escape')
  await targets.selectOption('LOCAL')
  await expect(page.getByRole('heading', { name: 'LOCAL 分支追蹤' })).toBeVisible()
  await expect(page.getByRole('button', { name: '環境設定' })).toHaveCount(0)
})

test('已驗證候選經既有命令派送到手動目標並可追溯凍結設定', async ({ page }) => {
  const data = targetLines()
  const sit = data.targets.find(({ id }) => id === 'sit')!
  sit.ci = { triggerMode: 'manual', deploymentJob: 'deploy_sit', artifactPaths: ['dist/release.json'] }
  const source = cms.targets.find(({ id }) => id === 'dev')!.current!
  const candidate: Run = {
    ...conflictRun, id: source.runId, boardId: deploying.id, status: 'succeeded', deployments: [],
    candidateId: source.runId, candidateSha: source.sha, artifactId: source.artifactId, targetEnvironment: 'DEV',
  }
  const deployed: Run = {
    ...candidate, id: 'cc07-sit-fanout', targetId: 'sit', targetEnvironment: 'SIT', status: 'queued',
    targetConfig: { targetId: 'sit', environment: 'SIT', configurationRevision: data.configRevision, ci: sit.ci },
  }
  await mockApi(page, {
    [`GET ${apiBoard}/lines`]: (route) => route.fulfill({ json: data }),
    [`GET ${apiBoard}/deployment-lines/runs/${candidate.id}`]: (route) => route.fulfill({ json: candidate }),
    [`GET ${apiBoard}/deployment-lines/runs/${deployed.id}`]: (route) => route.fulfill({ json: deployed }),
    [`POST ${apiBoard}/deployment-lines/candidates/${candidate.id}/deployments`]: (route) => {
      expect(route.request().postDataJSON()).toEqual({ expectedRevision: data.revision, targetIds: ['sit'] })
      return route.fulfill({ status: 202, json: { runs: [deployed] } })
    },
  })
  await signIn(page, `${prefix}${base}/runs/${candidate.id}`)
  await expect(page.getByRole('checkbox', { name: /正式/ })).toHaveCount(0)
  await page.getByRole('checkbox', { name: /SIT.*手動派送/ }).check()
  await page.getByRole('button', { name: '派送候選產物' }).click()
  await page.getByRole('link', { name: 'SIT · 查看組版' }).click()
  await expect(page.getByText('deploy_sit', { exact: true })).toBeVisible()
  await expect(page.getByText('dist/release.json', { exact: true })).toBeVisible()
  await expect(page.getByRole('link', { name: `組版 #${candidate.id}` })).toHaveAttribute('href', `${prefix}${base}/runs/${candidate.id}`)
})
