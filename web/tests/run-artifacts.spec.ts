import { createHash } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { expect, test } from '@playwright/test'
import type { RunArtifact } from '../src/artifactContracts'
import type { Board } from '../src/contracts'
import type { TargetRuntime } from '../src/deploymentLineContracts'
import { loadControlCenterCC01 } from './control-center-fixture'
import { conflictRun, deploying, lineView, mockApi, signIn } from './fixtures'

const { workspaces } = loadControlCenterCC01()
const commerce = workspaces[0]
const cms = commerce.boards[0]
const board: Board = { ...deploying, ...cms }
const target = cms.targets[0]
const current = target.current!
const legacy = cms.targets[1].current!
const boardPath = `/workspaces/${commerce.id}/boards/${cms.id}`
const artifactPath = `/boards/${cms.id}/runs/${current.runId}/artifacts`
const contents = Buffer.from([0, 72, 117, 115, 107, 121, 255])
const digest = createHash('sha256').update(contents).digest('hex')
const attachment: RunArtifact = {
  id: 'file-cms', boardId: cms.id, runId: current.runId, candidateId: current.runId, targetId: target.id,
  operationId: 'op-cms-dev', pipelineId: current.pipeline!.id, jobId: '911', candidateSha: current.sha,
  path: 'dist/版本清單.bin', filename: '版本清單.bin', sizeBytes: contents.length, sha256: digest,
  receivedAt: '2026-12-03T02:00:00Z', expiresAt: '2027-01-02T02:00:00Z', state: 'available',
}

test('目標頁籤按需查詢、下載原始位元組、翻頁與顯示過期', async ({ page }) => {
  const runtime: TargetRuntime = {
    targetId: target.id, targetEnvironment: target.environment, state: 'deploying', queue: [],
    current: { ...current, lineId: 'default', stageId: target.id },
  }
  const expired = { ...attachment, id: 'old-file', filename: '舊版.bin', path: 'dist/舊版.bin', state: 'expired' }
  let reads = 0
  let expiredWhileOpen = false
  let corrupt: 'header' | 'body' | undefined = 'header'
  let releaseList = () => {}
  const waitForList = new Promise<void>((resolve) => { releaseList = resolve })
  await mockApi(page, {
    'GET /workspaces/commerce/boards': (route) => route.fulfill({ json: [cms] }),
    [`GET /boards/${cms.id}`]: (route) => route.fulfill({ json: board }),
    [`GET /boards/${cms.id}/sync`]: (route) => route.fulfill({ json: {} }),
    [`GET /boards/${cms.id}/runs/summary`]: (route) => route.fulfill({ json: { boardId: cms.id, lists: [] } }),
    [`GET /boards/${cms.id}/lines`]: (route) => route.fulfill({ json: lineView(board) }),
    [`GET /boards/${cms.id}/deployment-lines/targets/${target.id}/runtime`]: (route) => route.fulfill({ json: runtime }),
    [`GET ${artifactPath}`]: async (route) => {
      reads++
      const search = new URL(route.request().url()).searchParams
      expect(search.get('targetId')).toBe(target.id)
      await waitForList
      const next = search.get('cursor') === 'older'
      await route.fulfill({ json: {
        boardId: cms.id, runId: current.runId,
        items: next ? [expired] : [{ ...attachment, state: expiredWhileOpen ? 'expired' : 'available' }],
        ...(next ? {} : { nextCursor: 'older' }),
      } })
    },
    [`GET ${artifactPath}/${attachment.id}/download`]: (route) => expiredWhileOpen
      ? route.fulfill({ status: 410, json: { code: 'artifact_expired' } })
      : route.fulfill({
        contentType: 'application/octet-stream', headers: { 'x-artifact-sha256': corrupt === 'header' ? 'wrong' : digest },
        body: corrupt === 'body' ? Buffer.alloc(contents.length) : contents,
      }),
  })
  await signIn(page, boardPath)
  const open = page.getByRole('button', { name: 'DEV 欄位設定' })
  await open.click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('tab', { name: '環境與 CI/CD' })).toBeVisible()
  expect(reads).toBe(0)
  await dialog.getByRole('tab', { name: '環境與 CI/CD' }).focus()
  await page.keyboard.press('ArrowRight')
  const artifacts = dialog.getByRole('tab', { name: '產物下載' })
  await expect(artifacts).toBeFocused()
  await expect(artifacts).toHaveAttribute('aria-selected', 'false')
  await page.keyboard.press('Enter')
  await expect(dialog.getByText('讀取附件…')).toBeVisible()
  releaseList()
  const panel = dialog.getByRole('tabpanel', { name: '產物下載' })
  await expect(panel.getByText(digest, { exact: true })).toBeVisible()
  const downloadButton = panel.getByRole('button', { name: `下載 ${attachment.filename}` })
  await downloadButton.click()
  await expect(panel.getByRole('alert')).toContainText('摘要與收件紀錄不符')
  corrupt = 'body'
  await downloadButton.click()
  await expect(panel.getByRole('alert')).toContainText('下載檔案的 SHA-256 與收件紀錄不符')
  corrupt = undefined
  const downloadEvent = page.waitForEvent('download')
  await downloadButton.click()
  const download = await downloadEvent
  expect(download.suggestedFilename()).toBe(attachment.filename)
  expect(await readFile(await download.path())).toEqual(contents)
  await panel.getByRole('button', { name: '載入更多附件' }).click()
  const oldRow = panel.getByRole('listitem').filter({ hasText: '舊版.bin' })
  await expect(oldRow.getByText('附件已過期')).toBeVisible()
  await expect(oldRow.getByRole('button')).toHaveCount(0)
  expiredWhileOpen = true
  await downloadButton.click()
  const newRow = panel.getByRole('listitem').filter({ hasText: attachment.filename })
  await expect(newRow.getByText('附件已過期')).toBeVisible()
  await expect(downloadButton).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(open).toBeFocused()
})

test('環境部署按需載入相符實體目標與版本的附件', async ({ page, baseURL }) => {
  let targetEnvironment = 'retired-dev'
  let reads = 0
  let completedReads = 0
  // StrictMode can cancel the first read when the artifact panel mounts.
  page.on('requestfinished', (request) => {
    if (request.method() === 'GET' && new URL(request.url()).pathname.endsWith(`/api/v1${artifactPath}`)) {
      completedReads++
    }
  })
  await mockApi(page, {
    'GET /workspaces/commerce/boards': (route) => route.fulfill({ json: [cms] }),
    [`GET /boards/${cms.id}/lines`]: (route) => route.fulfill({ json: lineView(board) }),
    [`GET /boards/${cms.id}/deployment-lines/targets/${target.id}/runtime`]: (route) => route.fulfill({ json: {
      targetId: target.id, targetEnvironment, state: 'confirmed', queue: [],
      current: { ...current, lineId: 'default', stageId: target.id },
    } satisfies TargetRuntime }),
    [`GET ${artifactPath}`]: (route) => {
      reads++
      expect(new URL(route.request().url()).searchParams.get('targetId')).toBe(target.id)
      return route.fulfill({ json: { boardId: cms.id, runId: current.runId, items: [attachment] } })
    },
  })
  const prefix = new URL(baseURL!).pathname.replace(/\/$/, '')
  await signIn(page, `${prefix}${boardPath}/environments?target=${target.id}`)
  await page.getByRole('button', { name: '環境設定' }).click()
  await page.getByRole('tab', { name: '產物下載' }).click()
  const panel = page.getByRole('tabpanel', { name: '產物下載' })
  await expect(panel.getByRole('alert')).toContainText('實體目標已變更')
  expect(reads).toBe(0)
  targetEnvironment = target.environment
  await panel.getByRole('button', { name: '重新載入', exact: true }).click()
  await expect(panel.getByText(attachment.filename, { exact: true })).toBeVisible()
  await expect(panel.getByLabel('執行與版本')).toHaveValue(current.runId)
  await expect.poll(() => completedReads).toBe(1)
})

test('手機組版明細顯示舊 run 空清單及附件讀取錯誤', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  const legacyPath = `/boards/${cms.id}/runs/${legacy.runId}/artifacts`
  let attempts = 0
  let available = false
  await mockApi(page, {
    'GET /workspaces/commerce/boards': (route) => route.fulfill({ json: [cms] }),
    [`GET /boards/${cms.id}/deployment-lines/runs/${legacy.runId}`]: (route) => route.fulfill({ json: {
      ...conflictRun, id: legacy.runId, boardId: cms.id, candidateSha: legacy.sha, status: 'succeeded',
      artifactId: legacy.artifactId, targetId: 'sit', targetEnvironment: legacy.environment,
    } }),
    [`GET ${legacyPath}`]: (route) => {
      attempts++
      return route.fulfill(!available ? { status: 503, json: { message: '附件查詢暫時無法使用。' } }
        : { json: { boardId: cms.id, runId: legacy.runId, items: [] } })
    },
  })
  await signIn(page, `${boardPath}/runs/${legacy.runId}`)
  const disclosure = page.getByText('產物下載', { exact: true })
  await expect(disclosure).toBeVisible()
  expect(attempts).toBe(0)
  await disclosure.click()
  await expect(page.getByText('附件查詢暫時無法使用。', { exact: true })).toBeVisible()
  available = true
  await page.getByRole('button', { name: '重新載入', exact: true }).click()
  await expect(page.getByText('這次執行尚無可下載附件。')).toBeVisible()
  await expect(page.getByRole('button', { name: '下載', exact: true })).toHaveCount(0)
})
