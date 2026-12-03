import { expect, test } from '@playwright/test'
import type { ConnectBoard } from '../src/contracts'
import type { ApplyDeploymentTemplate, DeploymentTemplateDraft, DeploymentTemplateVersion } from '../src/deploymentTemplateContracts'
import { deploying, lineView, mockApi, signIn } from './fixtures'

const workspace = { id: 'commerce', name: '商務平台', canManageDeploymentTemplates: true }
const workspaceUrl = `/workspaces/${workspace.id}`
const templatesUrl = `${workspaceUrl}/deployment-templates`
const boardTemplatePath = '/boards/payments/deployment-template'
const timestamp = '2026-11-29T01:23:00Z'

test('建立樣板、儲存新版並明確套用舊版', async ({ page }) => {
  const versions: DeploymentTemplateVersion[] = []
  let boardRevision = 10
  let appliedVersion: number | undefined
  let attempts = 0
  await mockApi(page, {
    'GET /workspaces': (route) => route.fulfill({ json: [workspace] }),
    [`GET ${templatesUrl}`]: (route) => route.fulfill({ json: {
      defaultTemplateId: versions.length ? 'shared' : null, templates: versions.slice(0, 1),
    } }),
    [`POST ${templatesUrl}`]: (route) => {
      const draft = route.request().postDataJSON() as DeploymentTemplateDraft
      expect(draft.baseBranch).toBe('integration')
      expect(draft.ticketBranchPattern).toBe('work/*')
      expect(draft.ticketBranchPatterns).toEqual(['work/*', 'hotfix/*'])
      expect(draft.targets.find(({ id }) => id === 'uat')?.successBranch).toBe('deploy/staging')
      versions.unshift({ ...draft, workspaceId: workspace.id, templateId: 'shared', version: 1, createdAt: timestamp, createdBy: 'admin' })
      return route.fulfill({ status: 201, json: versions[0] })
    },
    [`PUT ${templatesUrl}/shared`]: (route) => {
      const { expectedVersion, ...draft } = route.request().postDataJSON() as DeploymentTemplateDraft & { expectedVersion: number }
      expect(expectedVersion).toBe(1)
      expect(draft.targets.find(({ id }) => id === 'uat')?.successBranch).toBe('deploy/green')
      versions.unshift({ ...versions[0], ...draft, version: 2 })
      return route.fulfill({ json: versions[0] })
    },
    [`GET ${templatesUrl}/shared/versions`]: (route) => route.fulfill({ json: versions }),
    [`GET ${boardTemplatePath}`]: (route) => route.fulfill({ json: {
      boardId: 'payments', revision: boardRevision, configRevision: 1,
      source: appliedVersion ? { name: '內測', templateId: 'shared', version: appliedVersion } : undefined,
    } }),
    [`POST ${boardTemplatePath}`]: (route) => {
      const input = route.request().postDataJSON() as ApplyDeploymentTemplate
      expect(input.templateId).toBe('shared')
      expect(input.version).toBe(1)
      expect(input.expectedRevision).toBe(boardRevision)
      attempts++
      boardRevision++
      if (attempts === 1) return route.fulfill({ status: 409, json: { code: 'revision_conflict', currentRevision: boardRevision } })
      appliedVersion = input.version
      return route.fulfill({ json: {
        boardId: 'payments', revision: boardRevision, configRevision: 2,
        source: { name: '內測', templateId: 'shared', version: appliedVersion },
      } })
    },
  })
  await signIn(page, workspaceUrl)
  await page.getByRole('button', { name: '功能選單' }).click()
  await page.getByRole('link', { name: '部署樣板' }).click()
  await expect(page.getByRole('heading', { name: '尚未建立部署樣板' })).toBeVisible()
  await page.getByRole('button', { name: '新增樣板' }).click()
  await page.getByLabel('樣板名稱').fill('內測')
  await page.getByLabel('基底分支', { exact: true }).fill('integration')
  const rules = page.getByRole('group', { name: '分支比對規則' })
  await rules.getByLabel('比對樣式').fill('work/*')
  await rules.getByRole('button', { name: '新增規則' }).click()
  await rules.getByLabel('規則 2', { exact: true }).fill('hotfix/*')
  await page.getByRole('group', { name: 'UAT', exact: true }).getByLabel('成功部署分支').fill('deploy/staging')
  await page.getByRole('button', { name: '建立樣板' }).click()
  await expect(page.getByText('已儲存 內測 v1。')).toBeVisible()
  await expect(page.getByText('接入預設', { exact: true })).toBeVisible()

  await page.getByRole('button', { name: '編輯最新版' }).click()
  await page.getByRole('group', { name: 'UAT', exact: true }).getByLabel('成功部署分支').fill('deploy/green')
  await page.getByRole('button', { name: '儲存新版本' }).click()
  await expect(page.getByText('deploy/green')).toBeVisible()
  await page.getByLabel('版本歷史').selectOption('1')
  await expect(page.getByText('deploy/staging')).toBeVisible()
  await page.getByLabel('服務看板').selectOption('payments')
  await page.getByRole('button', { name: '檢視並套用 v1' }).click()
  expect(attempts).toBe(0)
  await page.getByRole('button', { name: '確認套用' }).click()
  await expect(page.getByRole('alert')).toContainText('看板設定或指派已更新')
  await expect(page.getByRole('button', { name: '確認套用' })).toBeDisabled()
  await page.getByRole('button', { name: '返回檢視' }).click()
  await page.getByRole('button', { name: '檢視並套用 v1' }).click()
  await expect(page.getByText('看板修訂 11')).toBeVisible()
  await page.getByRole('button', { name: '確認套用' }).click()
  await expect(page.getByText('已將 內測 v1 套用至 commerce/payments。')).toBeVisible()
  expect(attempts).toBe(2)
})

test('接入服務時沿用工作區樣板並保留自訂選項', async ({ page }) => {
  const template = {
    ...lineView(), version: 2, templateId: 'shared', workspaceId: workspace.id,
    name: '工作區內測', baseBranch: 'integration', ticketBranchPattern: 'work/*', createdAt: timestamp, createdBy: 'admin',
  }
  await mockApi(page, {
    'GET /workspaces': (route) => route.fulfill({ json: [workspace] }),
    [`GET ${templatesUrl}`]: (route) => route.fulfill({ json: { defaultTemplateId: 'shared', templates: [template] } }),
    [`POST ${workspaceUrl}/boards`]: (route) => {
      const input = route.request().postDataJSON() as ConnectBoard
      expect(input.name).toBe('付款服務')
      expect(input.settings).toBeUndefined()
      expect(input.skipWorkspaceTemplate).toBeUndefined()
      return route.fulfill({ status: 201, json: deploying })
    },
  })
  await signIn(page, `${workspaceUrl}/boards/new`)
  await expect(page.getByRole('option', { name: '工作區樣板 · 工作區內測' })).toBeAttached()
  await expect(page.getByLabel('基底分支')).toBeHidden()
  await page.getByLabel('接入預設').selectOption('custom')
  await expect(page.getByLabel('基底分支')).toBeVisible()
  await page.getByLabel('接入預設').selectOption('workspace')
  await page.getByLabel('看板名稱').fill('付款服務')
  await page.getByLabel('GitLab 實例').fill('https://gitlab.example.test')
  await page.getByLabel('GitLab Project ID').fill('123')
  await page.getByLabel('憑證參照', { exact: true }).fill('env:GITLAB_TOKEN')
  await page.getByRole('button', { name: '接入並建立看板' }).click()
  await expect(page).toHaveURL(/\/boards\/payments$/)
})
