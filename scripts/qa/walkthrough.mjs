import { readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { chromium, expect } from '@playwright/test'
import { createServer } from 'vite'

const input = JSON.parse(readFileSync(0, 'utf8'))
const report = join(input.evidenceDir, 'walkthrough.json')
const screenshot = (page, name) => page.screenshot({ path: join(input.evidenceDir, `${name}.png`), fullPage: true })

process.env.HUSKY_API_PROXY_TARGET = input.apiURL
let server
let browser
let stage = '啟動同一版 Web 和瀏覽器'
try {
  server = await createServer({ server: { host: '127.0.0.1', port: 0, strictPort: true } })
  await server.listen()
  const port = server.httpServer.address().port
  browser = await chromium.launch({ headless: true, channel: process.env.PLAYWRIGHT_CHROMIUM_CHANNEL })
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
  page.setDefaultTimeout(10_000)
  const workspacePath = `/workspaces/${encodeURIComponent(input.workspaceId)}`
  const releasePath = `${workspacePath}/boards/${encodeURIComponent(input.releaseBoardId)}`

  stage = '登入與核對 UAT 現行候選'
  await page.goto(`http://127.0.0.1:${port}${releasePath}`)
  await page.waitForLoadState('networkidle')
  await page.getByLabel('開發管理員 Token').fill(input.token)
  await page.getByRole('button', { name: '登入', exact: true }).click()
  const info = page.getByRole('button', { name: 'UAT 部署資訊' })
  await info.click()
  const uat = page.getByRole('dialog', { name: 'UAT 部署資訊' })
  await expect(uat.getByRole('heading', { name: /^(UAT 現行|現行版本)$/ })).toBeVisible()
  await expect(uat.getByRole('link', { name: new RegExp(`^release/${input.releaseKey} #`) })).toHaveAttribute('href', `${releasePath}/runs/${input.runId}`)
  await expect(uat.getByText(input.artifactId, { exact: true })).toBeVisible()
  await screenshot(page, 'uat')
  await page.keyboard.press('Escape')

  stage = '跨 repo 摘要與 SIT 衝突明細'
  await page.getByRole('link', { name: '跨服務開發進度', exact: true }).click()
  await page.getByRole('region', { name: '跨服務開發進度矩陣', exact: true })
    .getByRole('link', { name: input.ticket, exact: true }).click()
  const results = page.getByRole('region', { name: '共 3 筆服務分支' })
  await expect(results.getByText('共 3 筆服務分支')).toBeVisible()
  await screenshot(page, 'summary')
  const sit = results.getByRole('row').filter({ has: page.getByTitle(input.sitProjectPath, { exact: true }) })
  await sit.getByRole('link', { name: /^組版 #/ }).click()
  await expect(page.getByText('t11-conflict.txt', { exact: true })).toBeVisible()
  await expect(page.getByText('本次組版尚無部署嘗試。')).toBeVisible()
  await screenshot(page, 'conflict')

  stage = '從工單摘要開啟正式封存'
  await page.goBack()
  const release = results.getByRole('row').filter({ has: page.getByTitle(input.releaseProjectPath, { exact: true }) })
  const archiveEndpoint = `/api/v1/boards/${encodeURIComponent(input.releaseBoardId)}/archives`
  const snapshotEndpoint = `${archiveEndpoint}/${encodeURIComponent(input.archiveId)}`
  const archiveReads = []
  page.on('requestfinished', (request) => {
    const path = new URL(request.url()).pathname
    if (request.method() === 'GET' && (path === archiveEndpoint || path.startsWith(`${archiveEndpoint}/`))) {
      archiveReads.push(path)
    }
  })
  await release.getByRole('link', { name: `release/${input.releaseKey}`, exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`/archives\\?archive=${encodeURIComponent(input.archiveId)}$`))
  await expect(page.getByRole('heading', { name: '發版封存', exact: true })).toBeVisible()
  const archive = page.locator('.archive[open]')
  await expect(archive.getByText(input.mainSha, { exact: true }).first()).toBeVisible()
  await expect(archive.getByText(input.artifactId, { exact: true })).toBeVisible()
  await expect.poll(() => archiveReads).toEqual([snapshotEndpoint])
  await screenshot(page, 'archive')

  stage = '回封存清單並展開快照'
  await page.getByRole('link', { name: '回到封存清單', exact: true }).click()
  const summary = page.locator('.archive > summary').filter({ hasText: `release/${input.releaseKey} #` })
  await expect(summary).toBeVisible()
  await expect(page.locator('.archive-body')).toHaveCount(0)
  await expect.poll(() => archiveReads).toEqual([snapshotEndpoint, `${archiveEndpoint}/page`])
  await summary.click()
  await expect(archive.getByText(input.mainSha, { exact: true }).first()).toBeVisible()
  await expect.poll(() => archiveReads).toEqual([snapshotEndpoint, `${archiveEndpoint}/page`, snapshotEndpoint])

  stage = '切換到另一個工作區'
  await page.getByRole('button', { name: '功能選單', exact: true }).click()
  await page.getByRole('navigation', { name: '功能選單', exact: true })
    .locator(`a[href="/workspaces/${encodeURIComponent(input.otherWorkspaceId)}"]`).click()
  await expect(page.getByRole('heading', { name: '此工作區尚無可見的服務', exact: true })).toBeVisible()
  writeFileSync(report, JSON.stringify({ status: 'passed', stage }))
} catch {
  // Browser errors can include form values or request details.
  writeFileSync(report, JSON.stringify({ status: 'failed', stage }))
} finally {
  await browser?.close()
  await server?.close()
}
