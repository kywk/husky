import { expect, test } from '@playwright/test'
import { mockApi, signIn } from './fixtures'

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
  await page.getByRole('button', { name: '＋ 掃描' }).click()
  await page.getByLabel('啟用流程', { exact: true }).check()
  await expect(page.getByRole('spinbutton', { name: /門檻/ })).toHaveValue('75')
  await page.getByRole('spinbutton', { name: /門檻/ }).fill('0')
  await page.getByRole('link', { name: '看板', exact: true }).click()
  await page.getByRole('link', { name: '後續流程 · 已停用' }).click()
  await page.getByRole('button', { name: '儲存流程' }).click()
  await expect(page.getByText('重讀目前設定')).toBeVisible()
  await expect(page.getByText('捨棄未儲存草稿')).toBeVisible()
})
