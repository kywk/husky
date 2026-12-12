import { expect, test } from '@playwright/test'
import type { DeploymentLineSettings } from '../src/deploymentLineContracts'
import type { DeploymentTemplateDraft, DeploymentTemplateVersion } from '../src/deploymentTemplateContracts'
import { base, lineView, mockApi, signIn } from './fixtures'

test('RR-07 部署線保留路徑衝突草稿並可重新儲存', async ({ page }) => {
  let data = lineView()
  data.targets = data.targets.map(target => target.id === 'uat' ? { ...target, successBranch: 'deploy/staging' } : target)
  const revisions: number[] = []
  await mockApi(page, {
    'GET /boards/payments/lines': (route) => route.fulfill({ json: data }),
    'GET /boards/payments/settings': (route) => route.fulfill({ json: { baseBranch: 'main' } }),
    'PUT /boards/payments/lines': (route) => {
      const input = route.request().postDataJSON() as DeploymentLineSettings
      revisions.push(input.expectedRevision)
      const branch = input.targets.find(({ id }) => id === 'dev')?.successBranch
      if (branch === 'deploy/staging/next') return route.fulfill({ status: 400, json: {
        code: 'success_branch_overlap', message: '成功部署分支衝突。',
        details: { targetId: 'uat', branch: 'deploy/staging', otherTargetId: 'dev', otherBranch: branch },
      } })
      expect(branch).toBe('deploy/dev')
      data = { ...data, targets: input.targets, revision: data.revision + 1, configRevision: data.configRevision + 1 }
      return route.fulfill({ json: data })
    },
  })
  await signIn(page, `${base}/lines/settings`)
  await page.getByRole('button', { name: '實體目標', exact: true }).click()
  await page.getByRole('button', { name: 'DEV', exact: true }).click()
  await page.getByRole('button', { name: '部署目標設定' }).click()
  const branch = page.getByRole('dialog').getByLabel('成功部署分支')
  await branch.fill('deploy/staging/next')
  await page.getByRole('button', { name: '套用至部署線草稿' }).click()
  await page.getByRole('button', { name: '部署流程', exact: true }).click()
  const save = page.getByRole('button', { name: '儲存部署線設定' })
  await save.click()
  const overlap = page.getByRole('alert')
  await expect(overlap).toContainText('部署目標「UAT（uat）」的成功部署分支「deploy/staging」與「DEV（dev）」的分支「deploy/staging/next」衝突。')
  await page.getByRole('button', { name: '部署目標設定' }).click()
  await expect(branch).toHaveValue('deploy/staging/next')
  await expect(branch).toHaveAttribute('aria-invalid', 'true')
  await expect(branch).toHaveAccessibleDescription(/deploy\/staging\/next.*衝突/)
  await branch.fill('deploy/dev')
  await page.getByRole('button', { name: '套用至部署線草稿' }).click()
  await expect(overlap).toHaveCount(0)
  await save.click()
  await expect(page.getByText('已儲存部署線設定。')).toBeVisible()
  expect(revisions).toEqual([4, 4])
})

test('RR-07 樣板保留重名分支草稿並可重新儲存', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  const workspace = { id: 'commerce', name: '商務平台', canManageDeploymentTemplates: true }
  const templates = `/workspaces/${workspace.id}/deployment-templates`
  let version: DeploymentTemplateVersion | undefined
  await mockApi(page, {
    'GET /workspaces': (route) => route.fulfill({ json: [workspace] }),
    [`GET ${templates}`]: (route) => route.fulfill({ json: {
      defaultTemplateId: version?.templateId ?? null, templates: version ? [version] : [],
    } }),
    [`POST ${templates}`]: (route) => {
      const draft = route.request().postDataJSON() as DeploymentTemplateDraft
      const staging = draft.targets.find(({ id }) => id === 'uat')?.successBranch
      const sit = draft.targets.find(({ id }) => id === 'sit')?.successBranch
      expect(draft.name).toBe('內測')
      expect(staging).toBe('deploy/staging')
      if (sit === staging) return route.fulfill({ status: 400, json: {
        code: 'success_branch_overlap', message: '成功部署分支衝突。',
        details: { targetId: 'uat', branch: staging, otherTargetId: 'sit', otherBranch: sit },
      } })
      expect(sit).toBe('deploy/sit')
      version = { ...draft, workspaceId: workspace.id, templateId: 'shared', version: 1,
        createdAt: '2026-12-02T00:00:00Z', createdBy: 'admin' }
      return route.fulfill({ status: 201, json: version })
    },
  })
  await signIn(page, templates)
  await page.getByRole('button', { name: '新增樣板' }).click()
  await page.getByLabel('樣板名稱').fill('內測')
  const uat = page.getByRole('group', { name: 'UAT', exact: true }).getByLabel('成功部署分支')
  const sit = page.getByRole('group', { name: 'SIT', exact: true }).getByLabel('成功部署分支')
  await uat.fill('deploy/staging')
  await sit.fill('deploy/staging')
  const create = page.getByRole('button', { name: '建立樣板' })
  await create.click()
  const overlap = page.getByRole('alert')
  await expect(overlap).toContainText('部署目標「UAT（uat）」的成功部署分支「deploy/staging」與「SIT（sit）」的分支「deploy/staging」衝突。')
  await expect(overlap).toBeInViewport()
  await expect(page.getByLabel('樣板名稱')).toHaveValue('內測')
  await expect(uat).toHaveValue('deploy/staging')
  await expect(sit).toHaveValue('deploy/staging')
  await expect(uat).toHaveAttribute('aria-invalid', 'true')
  await expect(sit).toHaveAccessibleDescription(/SIT.*衝突/)
  await sit.fill('deploy/sit')
  await expect(overlap).toHaveCount(0)
  await create.click()
  await expect(page.getByText('已儲存 內測 v1。')).toBeVisible()
})
