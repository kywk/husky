import { expect, test, type Page } from '@playwright/test'
import type { Archive, ArchiveSummary, ArchiveSummaryPage, TicketEntry } from '../src/contracts'
import { base, deploying, mockApi, signIn } from './fixtures'

const listPath = `${base}/archives`
const archiveAPI = '/boards/payments/archives'
const publishedAt = '2026-12-01T08:00:00Z'
const summaries: ArchiveSummary[] = Array.from({ length: 51 }, (_, index) => ({
  id: `archive-${index + 1}`, releaseKey: `r${index + 1}`, runId: `run-${index + 1}`, publishedAt,
}))
const deletedCard = {
  cardId: 'card-124', branchRef: 'refs/heads/ticket/PAY-124-deleted', ticketKey: 'PAY-124', sha: 'e'.repeat(40), branchPresent: false,
}
const snapshot: Archive = {
  ...summaries[50], baseSha: 'a'.repeat(40), candidateSha: 'b'.repeat(40), mainSha: 'c'.repeat(40),
  artifactId: 'legacy-artifact', publishedBy: 'publisher',
  approval: { id: 'legacy-approval', runId: 'run-51', sha: 'b'.repeat(40), artifactId: 'legacy-artifact', actorId: 'reviewer', approvedAt: publishedAt },
  cards: [
    { cardId: 'card-132', branchRef: 'refs/heads/ticket/PAY-132', ticketKey: 'PAY-132', sha: 'd'.repeat(40), branchPresent: true },
    deletedCard,
  ],
}

function recordArchiveReads(page: Page) {
  const reads: string[] = []
  // React StrictMode can cancel the initial fetch in the development server.
  page.on('requestfinished', (request) => {
    const { pathname, search } = new URL(request.url())
    if (request.method() === 'GET' && pathname.startsWith(`/api/v1${archiveAPI}`)) {
      reads.push(pathname.slice('/api/v1'.length) + search)
    }
  })
  return reads
}

test('封存逐頁保留 API 順序，展開才讀取並掛載完整快照', async ({ page }) => {
  const firstCursor = 'page-two'
  const secondCursor = 'page-three'
  const pages = new Map<string | null, ArchiveSummaryPage>([
    [null, { items: summaries.slice(0, 25), nextCursor: firstCursor }],
    [firstCursor, { items: summaries.slice(25, 50), nextCursor: secondCursor }],
    [secondCursor, { items: summaries.slice(50) }],
  ])
  const reads = recordArchiveReads(page)
  await mockApi(page, {
    [`GET ${archiveAPI}/page`]: (route) => route.fulfill({ json: pages.get(new URL(route.request().url()).searchParams.get('cursor')) }),
    [`GET ${archiveAPI}/${snapshot.id}`]: (route) => route.fulfill({ json: snapshot }),
  })
  await signIn(page, listPath)

  const labels = (items: ArchiveSummary[]) => items.map((item) => `release/${item.releaseKey} #${item.runId}`)
  const rows = page.locator('.archive > summary strong')
  const next = page.getByRole('link', { name: '下一頁', exact: true })
  await expect(rows).toHaveText(labels(summaries.slice(0, 25)))
  await next.click()
  await expect(rows).toHaveText(labels(summaries.slice(25, 50)))
  await next.click()
  await expect(rows).toHaveText(labels([snapshot]))
  await expect(next).toHaveCount(0)
  await expect(page.locator('.archive-body')).toHaveCount(0)
  await expect.poll(() => reads).toEqual([
    `${archiveAPI}/page`, `${archiveAPI}/page?cursor=${firstCursor}`, `${archiveAPI}/page?cursor=${secondCursor}`,
  ])

  const summary = page.locator('.archive > summary')
  await summary.press('Enter')
  await expect(page.locator('.archive-cards strong')).toHaveText(['PAY-132', 'PAY-124'])
  await expect(page.getByText(deletedCard.branchRef, { exact: true })).toBeVisible()
  await expect(page.getByText(deletedCard.sha, { exact: true })).toBeVisible()
  await expect.poll(() => reads.slice(3)).toEqual([`${archiveAPI}/${snapshot.id}`])
  await summary.press('Enter')
  await expect(page.locator('.archive-body')).toHaveCount(0)

  await page.goBack()
  await expect(rows).toHaveText(labels(summaries.slice(25, 50)))
  await page.getByRole('link', { name: '回到最新紀錄' }).click()
  await expect(rows).toHaveText(labels(summaries.slice(0, 25)))
})

test('工單封存連結與重整直接讀取第三頁的舊快照', async ({ page }) => {
  const reads = recordArchiveReads(page)
  const ticket: TicketEntry = {
    boardId: deploying.id, repository: deploying.repository, branchRef: deletedCard.branchRef,
    archives: [{ id: snapshot.id, releaseKey: snapshot.releaseKey }],
  }
  await mockApi(page, {
    'GET /workspaces/commerce/tickets/PAY-124': (route) => route.fulfill({ json: [ticket] }),
    [`GET ${archiveAPI}/${snapshot.id}`]: (route) => route.fulfill({ json: snapshot }),
  })
  await signIn(page, '/workspaces/commerce/tickets/PAY-124')
  await page.getByRole('link', { name: `release/${snapshot.releaseKey}`, exact: true }).click()
  await expect(page).toHaveURL(new URL(`${listPath}?archive=${snapshot.id}`, page.url()).href)
  const record = page.locator('.archive[open]')
  await expect(record.getByText(snapshot.mainSha, { exact: true })).toBeVisible()
  await expect(record.getByText('UAT 核准者', { exact: true })).toBeVisible()
  await expect(record.getByText('部署線', { exact: true })).toHaveCount(0)
  await expect.poll(() => reads).toEqual([`${archiveAPI}/${snapshot.id}`])

  await page.reload()
  await page.getByLabel('開發管理員 Token').fill('browser-test-token')
  await page.getByRole('button', { name: '登入', exact: true }).click()
  await expect(record.getByText(snapshot.artifactId, { exact: true })).toBeVisible()
  await expect.poll(() => reads).toEqual([`${archiveAPI}/${snapshot.id}`, `${archiveAPI}/${snapshot.id}`])
  await page.getByRole('link', { name: '回到封存清單' }).click()
  await expect(page.getByRole('heading', { name: '尚無發版封存' })).toBeVisible()
  await expect.poll(() => reads.at(-1)).toBe(`${archiveAPI}/page`)
})

test('指定快照無法存取時顯示錯誤並可回封存清單', async ({ page }) => {
  const reads = recordArchiveReads(page)
  await mockApi(page)
  await signIn(page, `${listPath}?archive=missing-archive`)
  await expect(page.getByRole('alert')).toContainText('找不到此資料，或你的身分無法存取。')
  await expect.poll(() => reads).toEqual([`${archiveAPI}/missing-archive`])
  await page.getByRole('link', { name: '回到封存清單' }).click()
  await expect(page.getByRole('heading', { name: '尚無發版封存' })).toBeVisible()
})
