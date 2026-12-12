import { expect, test } from '@playwright/test'
import type { Board, ConfiguredReleaseCandidates, TicketEntry } from '../src/contracts'
import type { TargetRuntime } from '../src/deploymentLineContracts'
import { base, deploying, lineView, mockApi, signIn } from './fixtures'

test('工單摘要分別呈現各指派的現行證據、最近確認版本與失敗', async ({ page }) => {
  const evidence = {
    runId: 'slot-a-run', cardSha: '0'.repeat(40), sha: '1'.repeat(40), artifactId: 'slot-a-artifact',
    environment: 'slot-a', deployedAt: '2026-11-29T01:00:00Z', deploymentId: 'slot-a-proof',
    pipeline: { id: '801', url: 'https://gitlab.example.test/pipelines/801' },
  }
  const summary: TicketEntry[] = [{
    boardId: deploying.id, repository: deploying.repository, branchRef: 'refs/heads/ticket/PAY-124', cardId: 'card-pay-124',
    assignments: [
      { id: 'assignment-a', lineId: 'formal', lineName: '正式', stageId: 'a', stageName: '槽 A',
        targetId: 'slot-a', targetState: 'confirmed', current: evidence, lastConfirmed: evidence },
      { id: 'assignment-b', lineId: 'internal', lineName: '內測', stageId: 'b', stageName: '槽 B',
        targetId: 'slot-b', targetState: 'unknown', lastConfirmed: {
          ...evidence, runId: 'slot-b-run', environment: 'slot-b', deploymentId: 'slot-b-proof', artifactId: 'slot-b-artifact',
          pipeline: { id: '802', url: 'https://gitlab.example.test/pipelines/802' },
        }, latestRun: {
          runId: 'slot-b-failure', runStatus: 'failed', deploymentStatus: 'deployment_failed',
          reason: '槽 B 的環境回條待核對', pipeline: { id: '803', url: 'https://gitlab.example.test/pipelines/803' },
        } },
    ],
    archives: [{ id: 'archive-3', releaseKey: 'r1' }],
  }]
  await mockApi(page, { 'GET /workspaces/commerce/tickets/PAY-124': (route) => route.fulfill({ json: summary }) })
  await signIn(page, '/workspaces/commerce/tickets/PAY-124')
  await expect(page.getByRole('table')).toHaveAccessibleName('共 1 筆服務分支')
  const a = page.locator('.ticket-assignments > li').filter({ hasText: '正式／槽 A' })
  const b = page.locator('.ticket-assignments > li').filter({ hasText: '內測／槽 B' })
  await expect(a.getByText('現行版本', { exact: false })).toBeVisible()
  await expect(a.getByText('slot-a-artifact')).toBeVisible()
  await expect(a.getByRole('link', { name: '正式／槽 A' })).toHaveAttribute('href', `${base}?line=formal&assignment=assignment-a&card=card-pay-124&detail=1`)
  await expect(b.getByText('目標狀態待確認')).toBeVisible()
  await expect(b.getByText('此指派最近確認版本', { exact: false })).toBeVisible()
  await expect(b.getByText('槽 B 的環境回條待核對')).toBeVisible()
  await expect(b.getByRole('link', { name: '組版 #slot-b-failure' })).toHaveAttribute('href', `${base}/runs/slot-b-failure`)
  await expect(b.getByRole('link', { name: 'Pipeline #803' })).toHaveAttribute('href', 'https://gitlab.example.test/pipelines/803')
  await expect(page.getByRole('link', { name: 'release/r1' })).toHaveAttribute('href', `${base}/archives?archive=archive-3`)
})

test('自訂批次只核准指定環境現行候選，發版沿用同一核准與產物', async ({ page }) => {
  const releaseId = 'release-a'
  const binding = { lineId: 'formal', stageId: 'staging', releaseStageId: 'ship' }
  const board: Board = {
    ...deploying,
    lists: deploying.lists.map((list) => list.id === releaseId ? { ...list, releaseScope: binding } : list),
    environments: { ...deploying.environments, UAT: { ...deploying.environments.UAT!, state: 'confirmed', active: null } },
  }
  const selection = { runId: 'staging-run', artifactId: 'tested-artifact' }
  const candidate = { ...selection, sha: '2'.repeat(40) }
  let view: ConfiguredReleaseCandidates = {
    boardId: board.id, releaseListId: releaseId, candidates: [candidate],
    batch: { ...binding, configRevision: 3, targetId: 'staging', verificationEnvironment: 'uat-formal' },
  }
  await page.clock.install()
  await mockApi(page, {
    'GET /boards/payments': (route) => route.fulfill({ json: board }),
    'GET /releases/release-a/candidates': (route) => route.fulfill({ json: view }),
    'POST /releases/release-a/approvals': async (route) => {
      expect(route.request().postDataJSON()).toEqual(selection)
      await route.fulfill({ status: 201, json: { ...candidate, id: 'staging-approval', actorId: 'tester', approvedAt: '2026-11-29T01:00:00Z' } })
    },
    'POST /releases/release-a/publish': async (route) => {
      expect(route.request().postDataJSON()).toEqual({ ...selection, approvalId: 'staging-approval' })
      await route.fulfill({ status: 202, json: { ...selection, id: 'job-3', releaseListId: releaseId, boardId: board.id, status: 'queued' } })
    },
    'GET /publishes/job-3': (route) => route.fulfill({ json: { ...selection, id: 'job-3', releaseListId: releaseId, boardId: board.id, status: 'queued' } }),
  })
  await signIn(page, `${base}/releases/${releaseId}`)
  await expect(page.getByRole('heading', { name: '驗收核准' })).toBeVisible()
  await expect(page.getByText('uat-formal', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: '核准現行驗收候選' })).toHaveCount(0)
  view = { ...view, current: candidate }
  await page.clock.fastForward(5_200)
  await page.getByRole('button', { name: '核准現行驗收候選' }).click()
  await page.getByRole('dialog').getByRole('button', { name: '核准驗收', exact: true }).click()
  await expect(page.getByText('已記錄組版 #staging-run 的驗收核准。')).toBeVisible()
  await page.getByRole('button', { name: '申請正式發版' }).click()
  await page.getByRole('dialog').getByRole('button', { name: '確認正式發版' }).click()
  await expect(page.getByText('發版排隊中')).toBeVisible()
  await expect(page.getByRole('link', { name: '回到看板' })).toHaveAttribute('href', `${base}?line=formal`)
})

test('A/B 槽各自顯示部署證據，只有含外部回條的槽顯示觀測權重', async ({ page }) => {
  const lines = lineView(deploying)
  lines.lines.push({ id: 'experiment', name: 'A/B', stages: [
    { id: 'a', name: '槽 A', kind: 'deploy', targetId: 'slot-a' },
    { id: 'b', name: '槽 B', kind: 'deploy', targetId: 'slot-b' },
  ] })
  lines.targets.push(
    { id: 'slot-a', name: 'Slot A', environment: 'experiment/a' },
    { id: 'slot-b', name: 'Slot B', environment: 'experiment/b' },
  )
  const baseProof = {
    lineId: 'experiment', stageId: 'a', runId: 'a-run', sha: 'a'.repeat(40), artifactId: 'experiment-a',
    deploymentId: 'deployment-a', deployedAt: '2026-11-29T01:00:00Z',
  }
  const a: TargetRuntime = {
    targetId: 'slot-a', targetEnvironment: 'experiment/a', state: 'confirmed', queue: [],
    current: { ...baseProof, routing: {
      weightBps: 2500, controller: 'gateway', receiptId: 'route-reading-a', observedAt: baseProof.deployedAt,
    } },
  }
  const b: TargetRuntime = {
    targetId: 'slot-b', targetEnvironment: 'experiment/b', state: 'unknown', queue: [],
    current: { ...baseProof, stageId: 'b', runId: 'b-run', sha: 'b'.repeat(40), artifactId: 'experiment-b', deploymentId: 'deployment-b' },
    latest: { runId: 'b-failed', lineId: 'experiment', stageId: 'b', status: 'failed', reason: '部署回條待核對' },
  }
  await mockApi(page, {
    'GET /boards/payments/lines': (route) => route.fulfill({ json: lines }),
    'GET /boards/payments/deployment-lines/targets/slot-a/runtime': (route) => route.fulfill({ json: a }),
    'GET /boards/payments/deployment-lines/targets/slot-b/runtime': (route) => route.fulfill({ json: b }),
  })
  await signIn(page, `${base}?line=experiment`)
  await page.getByRole('button', { name: '查看 槽 A 的部署目標 Slot A' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByText('deployment-a')).toBeVisible()
  await expect(dialog.getByText('25%', { exact: true })).toBeVisible()
  await expect(dialog.getByText('gateway · route-reading-a')).toBeVisible()
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: '查看 槽 B 的部署目標 Slot B' }).click()
  await expect(dialog.getByText('deployment-b')).toBeVisible()
  await expect(dialog.getByRole('heading', { name: '最近確認版本' })).toBeVisible()
  await expect(dialog.getByText('部署時路由權重')).toHaveCount(0)
  await expect(dialog.getByRole('link', { name: '組版 #b-failed' })).toHaveAttribute('href', `${base}/runs/b-failed`)
})
