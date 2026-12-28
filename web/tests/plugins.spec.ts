import { expect, test } from '@playwright/test'
import { mockApi, signIn } from './fixtures'
import { expectVisibleTextInNames } from './accessibility'

test('後續流程從欄首編輯，往返保留草稿與零值，衝突不覆蓋', async ({ page }) => {
  const b = '/boards/payments/plugins'
  const flow = {
    lineId: 'default',
    stageId: 'dev',
    revision: 3,
    topologyRevision: 1,
    defaultsRevision: 2,
    trigger: 'deployment.succeeded',
    source: { mode: 'sha' },
    enabled: false,
    groups: [],
  }
  const v = {
    versionId: 'scan',
    templateId: 'scan',
    status: 'published',
    displayName: '掃描',
    version: '1.0.0',
    schema: {
      inputs: {},
      parameters: { threshold: { type: 'integer', label: '門檻', default: 80, overridable: true } },
    },
  }
  await mockApi(page, {
    ['GET ' + b + '/capabilities']: (route) => route.fulfill({ json: { enabled: true, read: true, edit: true } }),
    ['GET ' + b + '/flows']: (route) => route.fulfill({ json: { items: [flow] } }),
    ['GET ' + b + '/flows/default/dev']: (route) => route.fulfill({ json: flow }),
    ['GET ' + b + '/defaults/scan']: (route) =>
      route.fulfill({ json: { revision: 2, overrides: { threshold: 75 } } }),
    'GET /workspaces/commerce/plugins/templates': (route) => route.fulfill({ json: { items: [v] } }),
    ['PUT ' + b + '/flows/default/dev']: async (route) => {
      expect(route.request().headers()['idempotency-key']).toBeTruthy()
      const payload = route.request().postDataJSON()
      expect(payload.expectedRevision).toBe(3)
      expect(payload.enabled).toBe(true)
      expect(payload.groups[0].steps[0].overrides.threshold).toBe(0)
      await route.fulfill({ status: 409, json: { code: 'revision_conflict' } })
    },
  })
  await signIn(page)
  await page.getByRole('link', { name: '後續流程 · 已停用' }).click()
  await expectVisibleTextInNames(page)
  await page.getByRole('button', { name: /^加入 掃描，.*版本 1\.0\.0$/ }).click()
  await page.getByLabel('啟用流程', { exact: true }).check()
  await expect(page.getByRole('spinbutton', { name: /門檻/ })).toHaveValue('75')
  await page.getByRole('spinbutton', { name: /門檻/ }).fill('0')
  await page.getByRole('link', { name: '看板', exact: true }).click()
  await page.getByRole('link', { name: '後續流程 · 已停用' }).click()
  await page.getByRole('button', { name: '儲存流程' }).click()
  await expect(page.getByRole('button', { name: '重讀目前設定' })).toBeVisible()
  await expect(page.getByRole('button', { name: '捨棄未儲存草稿' })).toBeVisible()
})

const component = (id: string, displayName: string, category: string, inputs = {}) => ({
  versionId: id, templateId: id, status: 'published', displayName, category, version: '1.0.0',
  schema: { inputs, parameters: {}, outputs: [] },
})

test('流程畫布可拖放成平行或依序的組，缺少必要輸入時指出元件', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 1000 })
  const b = '/boards/payments/plugins'
  const flow = { lineId: 'default', stageId: 'dev', revision: 1, topologyRevision: 1, defaultsRevision: 1,
    trigger: 'deployment.succeeded', source: { mode: 'sha' }, enabled: true, groups: [] }
  const saved: { groups: { steps: { versionId: string }[] }[] }[] = []
  const versions = [
    component('scan', '弱點掃描', 'security'),
    component('docs', '更新文件', 'documentation'),
    component('mail', '寄送通知', 'notification', {
      source: 'none', artifacts: 'none', upstream: [{ name: '報告', mediaType: 'text/plain', required: true }],
    }),
  ]
  await mockApi(page, {
    [`GET ${b}/capabilities`]: route => route.fulfill({ json: { enabled: true, read: true, edit: true } }),
    [`GET ${b}/flows`]: route => route.fulfill({ json: { items: [flow] } }),
    [`GET ${b}/flows/default/dev`]: route => route.fulfill({ json: flow }),
    ...Object.fromEntries(versions.map(({ versionId }) => [`GET ${b}/defaults/${versionId}`,
      (route: import('@playwright/test').Route) => route.fulfill({ json: { revision: 1, overrides: {} } })])),
    'GET /workspaces/commerce/plugins/templates': route => route.fulfill({ json: { items: versions } }),
    [`PUT ${b}/flows/default/dev`]: route => {
      saved.push(route.request().postDataJSON())
      return route.fulfill({ status: 422, json: { code: 'invalid_flow' } })
    },
  })
  await signIn(page)
  await page.getByRole('link', { name: /^後續流程 · 0/ }).first().click()

  const canvas = page.getByRole('region', { name: '流程畫布' })
  const palette = page.getByRole('region', { name: '元件庫' })
  const next = canvas.getByRole('button', { name: '新增下一組' })
  const first = canvas.getByRole('group', { name: '第 1 組', exact: true })
  const second = canvas.getByRole('group', { name: '第 2 組', exact: true })
  await palette.getByRole('button', { name: /^加入 弱點掃描，.*版本 1\.0\.0$/ }).dragTo(next)
  await expect(first).toContainText('依序執行')
  await palette.getByRole('button', { name: /^加入 更新文件，.*版本 1\.0\.0$/ }).dragTo(first)
  await expect(first).toContainText('平行執行')
  await expect(first.locator('.node')).toHaveCount(2)
  await first.locator('.node').filter({ hasText: '更新文件' }).dragTo(next)
  await expect(first.locator('.node')).toHaveText([/弱點掃描/])
  await expect(second.locator('.node')).toHaveText([/更新文件/])

  await page.getByRole('button', { name: '儲存流程' }).click()
  await expect.poll(() => saved.length).toBe(1)
  expect(saved[0].groups.map(({ steps }) => steps.map(({ versionId }) => versionId))).toEqual([['scan'], ['docs']])
  await expect(page.getByRole('alert').first()).not.toContainText('invalid_flow')

  await second.getByRole('button', { name: '平行加入第 2 組' }).press('Enter')
  await page.getByRole('dialog').getByRole('button', { name: /寄送通知/ }).press('Enter')
  await page.getByRole('button', { name: '儲存流程' }).click()
  await expect(page.getByRole('alert')).toContainText('「寄送通知」缺少必要輸入 報告')
  await expect(canvas.locator('.node[aria-pressed="true"]')).toContainText('寄送通知')
  expect(saved).toHaveLength(1)

  await page.setViewportSize({ width: 390, height: 844 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)
})

test('執行紀錄以左清單右詳情呈現檢查結果與門檻', async ({ page }) => {
  const b = '/boards/payments/plugins'
  const run = { id: 'run-1', boardId: 'payments', kind: 'automatic', lineId: 'default', stageId: 'dev', execution: 'succeeded', check: 'advisory',
    trigger: 'deployment.succeeded', createdAt: '2026-12-01T03:00:00Z',
    steps: [{ id: 's1', versionId: 'scan', execution: 'succeeded', check: 'advisory', score: 72, threshold: 85 }] }
  await mockApi(page, {
    [`GET ${b}/capabilities`]: route => route.fulfill({ json: { enabled: true, read: true } }),
    [`GET ${b}/flows`]: route => route.fulfill({ json: { items: [] } }),
    [`GET ${b}/runs`]: route => route.fulfill({ json: { items: [run] } }),
    [`GET ${b}/runs/run-1`]: route => route.fulfill({ json: run }),
    'GET /workspaces/commerce/plugins/templates': route => route.fulfill({ json: { items: [component('scan', '弱點掃描', 'security')] } }),
  })
  await signIn(page)
  await page.getByRole('link', { name: '執行紀錄', exact: true }).click()
  const records = page.locator('.records')
  await expect(records.getByRole('navigation').getByRole('link')).toHaveCount(1)
  await expect(records.getByText(/72 分/)).toBeVisible()
  await expect(records.getByText(/門檻 85/)).toBeVisible()
  await expect(records.getByText('advisory')).toBeHidden()
})
