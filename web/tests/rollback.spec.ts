import { expect, test } from '@playwright/test'
import type { Rollback, RollbackVersions } from '../src/contracts'
import type { RollbackHold } from '../src/governanceContracts'
import { base, deploying as board, mockApi, signIn } from './fixtures'

const version = {
  archiveId: 'archive-1', releaseKey: '20261201', sha: 'b'.repeat(40), artifactId: 'sha256:old',
  publishedAt: '2026-12-01T00:00:00Z', publishedBy: 'alice', targetEnvironment: 'production',
}
const versions: RollbackVersions = {
  enabled: true, targets: [{ targetEnvironment: 'production' }], items: [version],
}
const failed: Rollback = {
  ...version, id: 'rollback-1', boardId: board.id, status: 'failed', code: 'production_failed',
  reason: '退版部署失敗，請處理 pipeline 問題後重試。', requestedBy: 'alice', requestedAt: '2026-12-02T00:00:00Z',
  requestReason: '付款失敗', retryable: true,
}
const hold: RollbackHold = {
  ...version, id: 'hold-1', rollbackId: failed.id, rollbackStatus: 'succeeded', requestReason: '付款失敗',
  createdAt: '2026-12-02T00:00:00Z',
}

test('未啟用退版時不顯示入口', async ({ page }) => {
  await mockApi(page, {
    'GET /boards/payments/rollback-versions': (route) => route.fulfill({ json: { ...versions, enabled: false } }),
  })
  const loaded = page.waitForResponse((response) => response.url().endsWith('/rollback-versions'))
  await signIn(page, `${base}/archives`)
  await loaded
  await expect(page.getByRole('heading', { name: '發版封存', exact: true })).toBeVisible()
  await expect(page.getByRole('link', { name: '退版', exact: true })).toHaveCount(0)
})

test('勾選資料相容性後退版，失敗可重試', async ({ page }) => {
  let items: Rollback[] = []
  let created: unknown
  let retried = false
  await mockApi(page, {
    'GET /boards/payments/rollback-versions': (route) => route.fulfill({ json: versions }),
    'GET /boards/payments/rollbacks': (route) => route.fulfill({ json: { items } }),
    'POST /boards/payments/rollbacks': (route) => {
      created = route.request().postDataJSON()
      items = [failed]
      return route.fulfill({ status: 202, json: failed })
    },
    'POST /boards/payments/rollbacks/rollback-1/retry': (route) => {
      retried = true
      items = [{ ...failed, status: 'deploying', reason: '', retryable: false }]
      return route.fulfill({ status: 202, json: items[0] })
    },
  })
  await signIn(page, `${base}/archives`)
  await page.getByRole('link', { name: '退版', exact: true }).click()

  await page.getByRole('button', { name: '退到此版本' }).click()
  const confirm = page.getByRole('button', { name: '確認退版' })
  await page.getByLabel('退版原因').fill('付款失敗')
  await expect(confirm).toBeDisabled()
  await page.getByLabel('我已評估舊版本與目前資料的相容性').check()
  await confirm.click()
  await expect(page.getByText(failed.reason!)).toBeVisible()
  expect(created).toEqual({ archiveId: 'archive-1', reason: '付款失敗', dataCompatibilityAcknowledged: true })

  await page.getByRole('button', { name: '重試退版' }).click()
  await page.getByRole('button', { name: '確認重試' }).click()
  await expect(page.getByText('退版部署中')).toBeVisible()
  await expect(page.getByRole('button', { name: '退到此版本' })).toBeDisabled()
  expect(retried).toBe(true)
})

test('退版保留期間發版須填處理說明並重新核准', async ({ page }) => {
  const release = board.lists.find((list) => list.kind === 'release')!
  const candidate = { runId: 'run-1', artifactId: 'sha256:abc', sha: 'a'.repeat(40) }
  const published: unknown[] = []
  await mockApi(page, {
    'GET /boards/payments/governance': (route) => route.fulfill({ json: {
      boardId: 'payments', revision: 1, requireSecondApprover: false, secondApproverForced: false,
      rollbackHold: hold, rollbackHolds: [hold],
    } }),
    [`GET /releases/${release.id}/legacy-candidates`]: (route) => route.fulfill({ json: {
      boardId: board.id, releaseListId: release.id, listRevision: release.revision, candidates: [candidate],
    } }),
    [`POST /releases/${release.id}/publish`]: (route) => {
      published.push(route.request().postDataJSON())
      return route.fulfill({ status: 409, json: published.length === 1
        ? { code: 'rollback_acknowledgement_required', message: '須確認退版保留。', details: { holdId: 'hold-1' } }
        : { code: 'approval_predates_rollback', message: '核准早於退版。' } })
    },
  })
  await signIn(page, `${base}/releases/${release.id}`)
  await expect(page.getByRole('status', { name: '退版保留' })).toContainText('正式環境落後 main')

  await page.getByRole('button', { name: '申請正式發版' }).click()
  const confirm = page.getByRole('button', { name: '確認正式發版' })
  await confirm.click()
  await expect(confirm).toBeDisabled()
  await page.getByLabel('退版處理說明').fill('本批修正付款')
  await confirm.click()
  await expect(page.getByText('這個核准早於退版。')).toBeVisible()
  expect(published[1]).toMatchObject({ rollbackAcknowledgement: { holdId: 'hold-1', note: '本批修正付款' } })
})
