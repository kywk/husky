import { expect, test } from '@playwright/test'
import type { BoardRunSummary, Run, RunHistoryPage } from '../src/contracts'
import { base, conflictRun, deploying, mockApi, runSummary, signIn } from './fixtures'

test('看板只輪詢摘要，保留較舊列表狀態及目標最近失敗', async ({ page }) => {
  const card = deploying.lists[3].cards[0]
  const summary: BoardRunSummary = {
    ...runSummary,
    lists: [{
      id: 'old-release', listId: 'release-a', status: 'blocked',
      steps: [{ cardId: card.id, inputSha: card.sha, status: 'merged' }],
    }, ...runSummary.lists],
  }
  let summaryReads = 0
  let legacyReads = 0
  let failureReads = 0
  await page.clock.install()
  await mockApi(page, {
    'GET /boards/payments/runs/summary': (route) => {
      summaryReads++
      return route.fulfill({ json: summary })
    },
    'GET /boards/payments/runs': (route) => {
      legacyReads++
      return route.fulfill({ json: [] })
    },
    'GET /boards/payments/environments/UAT/run-failure': (route) => {
      failureReads++
      return route.fulfill({ json: {
        boardId: deploying.id, environment: 'UAT',
        failure: { runId: 'archived-failure', status: 'deployment_failed', at: '2026-11-29T14:00:05+08:00' },
      } })
    },
  })
  await signIn(page)
  const oldList = page.getByRole('region', { name: 'release/20261205' })
  await expect(oldList.getByRole('link', { name: '組版 #old-release 組版阻塞' })).toBeVisible()
  await expect(oldList.getByRole('link', { name: '已合入' })).toHaveAttribute('href', `${base}/runs/old-release`)
  const newerList = page.getByRole('region', { name: 'release/20261212' })
  await expect(newerList.getByRole('link', { name: '組版 #2 組版阻塞' })).toBeVisible()
  await expect(newerList.getByRole('listitem').getByText('合併衝突')).toHaveCount(0)

  await page.clock.fastForward(5_200)
  await expect.poll(() => summaryReads).toBeGreaterThan(1)
  expect(legacyReads).toBe(0)
  expect(failureReads).toBe(0)

  await page.getByRole('button', { name: /^UAT .*部署資訊$/ }).click()
  const dialog = page.getByRole('dialog', { name: 'UAT 部署資訊' })
  await expect(dialog.getByRole('link', { name: 'release/20261205 #3' })).toBeVisible()
  await expect(dialog.getByText('部署失敗')).toBeVisible()
  await expect(dialog.getByRole('link', { name: '組版 #archived-failure' })).toHaveAttribute('href', `${base}/runs/archived-failure`)
})

test('組版紀錄依游標讀取配置部署線與舊組版，點開才取得完整明細', async ({ page }) => {
  const cursor = 'older+cursor'
  const legacy: RunHistoryPage['items'][number] = {
    id: conflictRun.id, listId: conflictRun.listId, releaseKey: conflictRun.releaseKey,
    environment: 'UAT', lineId: 'default', stageId: 'uat', targetId: 'uat', targetEnvironment: 'UAT',
    createdAt: conflictRun.createdAt, status: 'blocked',
  }
  const configured: RunHistoryPage['items'][number] = {
    ...legacy, id: 'configured', listId: undefined, releaseKey: undefined, lineId: 'internal',
    stageId: 'verification', environment: 'internal/b', targetId: 'slot-b', targetEnvironment: 'internal/b',
    status: 'failed', deploymentStatus: 'ci_failed',
    pipeline: { id: '847', url: 'https://gitlab.example.test/pipelines/847' },
  }
  const seenCursors: (string | null)[] = []
  let detailReads = 0
  let oldListReads = 0
  await page.clock.install()
  await mockApi(page, {
    'GET /boards/payments/runs': (route) => {
      oldListReads++
      return route.fulfill({ json: [] })
    },
    'GET /boards/payments/runs/history': (route) => {
      const requestCursor = new URL(route.request().url()).searchParams.get('cursor')
      seenCursors.push(requestCursor)
      const data: RunHistoryPage = requestCursor === cursor
        ? { boardId: deploying.id, items: [legacy] }
        : { boardId: deploying.id, items: [configured], nextCursor: cursor }
      return route.fulfill({ json: data })
    },
    'GET /boards/payments/deployment-lines/runs/2': (route) => {
      detailReads++
      return route.fulfill({ json: conflictRun satisfies Run })
    },
  })
  await signIn(page, `${base}/runs`)
  const row = page.getByRole('row').filter({ hasText: '#configured' })
  await expect(row).toContainText('internal／verification')
  await expect(row).toContainText('internal/b')
  await expect(row).toContainText('CI 失敗')
  await expect(row.getByRole('link', { name: 'Pipeline #847' })).toBeVisible()
  // StrictMode can cancel and restart the initial request during mount.
  const initialReads = [...seenCursors]
  expect(new Set(initialReads)).toEqual(new Set([null]))
  await page.clock.fastForward(10_500)
  expect(seenCursors).toEqual(initialReads)
  expect(detailReads).toBe(0)
  expect(oldListReads).toBe(0)

  await page.getByRole('link', { name: '下一頁' }).click()
  await expect(page.getByRole('row').filter({ hasText: 'release/20261212' })).toContainText('default／uat')
  await expect(page.getByRole('link', { name: '下一頁' })).toHaveCount(0)
  await expect(page.getByRole('link', { name: '回到最新紀錄' })).toHaveAttribute('href', `${base}/runs`)
  expect(seenCursors).toEqual([...initialReads, cursor])
  expect(detailReads).toBe(0)

  await page.getByRole('link', { name: '#2', exact: true }).click()
  await expect(page.getByRole('heading', { name: '組版快照' })).toBeVisible()
  await expect(page.getByText('internal/payments/service.go')).toBeVisible()
  expect(detailReads).toBeGreaterThan(0)
})
