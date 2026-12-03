import { readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { chromium, expect } from '@playwright/test'
import { createServer } from 'vite'

const input = JSON.parse(readFileSync(0, 'utf8'))
process.env.HUSKY_API_PROXY_TARGET = input.apiURL
const server = await createServer({ server: { host: '127.0.0.1', port: 0, strictPort: true } })
let browser
try {
  await server.listen()
  const base = `http://127.0.0.1:${server.httpServer.address().port}`
  browser = await chromium.launch({ channel: process.env.PLAYWRIGHT_CHROMIUM_CHANNEL })
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
  page.setDefaultTimeout(12000)
  await page.goto(`${base}/workspaces/${input.workspaceId}/boards/${input.boardId}`)
  await page.getByLabel('開發管理員 Token').fill(input.token)
  await page.getByRole('button', { name: '登入', exact: true }).click()
  for (const name of ['正式', '內測']) {
    await page.getByRole('tab', { name, exact: true }).click()
    const panel = page.getByRole('tabpanel', { name, exact: true })
    await expect(panel.getByRole('region', { name: 'DEV', exact: true })).toContainText(input.ticket)
  }
  await page.getByRole('button', { name: /查看 UAT 的部署目標/ }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByText(input.artifactId, { exact: true })).toBeVisible()
  await page.screenshot({ path: join(input.evidenceDir, 'internal-uat.png') })
  await page.keyboard.press('Escape')
  await page.getByRole('link', { name: '跨服務開發進度', exact: true }).click()
  await page.getByRole('region', { name: '跨服務開發進度矩陣', exact: true })
    .getByRole('link', { name: input.ticket, exact: true }).click()
  const result = page.getByRole('row').filter({ hasText: 'refs/heads/ticket/' + input.ticket })
  await expect(result).toContainText('正式')
  await expect(result).toContainText('內測')
  await page.screenshot({ path: join(input.evidenceDir, 'ticket-lines.png') })
  writeFileSync(join(input.evidenceDir, 'walkthrough.json'), JSON.stringify({status: 'passed', stage: '雙線看板與工單摘要'}))
} catch (err) {
  const reason = String(err.message).split('Call log:')[0].replaceAll(input.token, '[redacted]')
  writeFileSync(join(input.evidenceDir, 'walkthrough.json'), JSON.stringify({status: 'failed', stage: reason.slice(0, 800)}))
} finally {
  await browser?.close()
  await server.close()
}
