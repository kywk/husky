import { expect, test } from '@playwright/test'
import type { ConnectBoard, GitLabProject, WorkspaceGitLab, WorkspaceGitLabInput } from '../src/contracts'
import { deploying, mockApi, signIn } from './fixtures'

const workspace = { id: 'commerce', name: '商務平台', canManageGitLab: true }
const base = `/workspaces/${workspace.id}`
const payments: GitLabProject = {
  id: deploying.repository.projectId,
  name: '付款服務',
  path: 'commerce/platform/payments',
  defaultBranch: 'trunk',
  visibility: 'private',
  archived: false,
  registered: false,
}

test('儲存工作區 GitLab 連線後，搜尋並選取專案建立看板', async ({ page }) => {
  let config: WorkspaceGitLab = {
    baseUrl: '', groupIdentifier: '', includeSubgroups: false, authentication: 'none',
    credentialRef: '', webhookSecretRef: '', skipTlsVerify: false, revision: 0,
  }
  await mockApi(page, {
    'GET /workspaces': (route) => route.fulfill({ json: [workspace] }),
    [`GET ${base}/gitlab`]: (route) => route.fulfill({ json: config }),
    [`PUT ${base}/gitlab`]: (route) => {
      const input = route.request().postDataJSON() as WorkspaceGitLabInput
      expect(input).toMatchObject({
        baseUrl: 'https://gitlab.example.test',
        groupIdentifier: 'commerce/platform',
        includeSubgroups: true, authentication: 'token', accessToken: 'glpat-browser-test',
        skipTlsVerify: true,
      })
      const { accessToken, expectedRevision, ...settings } = input
      config = { ...settings, revision: expectedRevision + 1 }
      return route.fulfill({ json: config })
    },
    [`GET ${base}/gitlab/projects`]: (route) => {
      const params = new URL(route.request().url()).searchParams
      expect(params.get('revision')).toBe('1')
      expect(route.request().url()).not.toContain('glpat-browser-test')
      if (params.get('search') === 'payments') return route.fulfill({ json: { items: [payments] } })
      if (params.get('cursor') === '2') return route.fulfill({ json: { items: [payments] } })
      return route.fulfill({ json: {
        items: [{ ...payments, id: '91', name: '事件服務', path: 'commerce/platform/events', registered: true }],
        nextCursor: '2',
      } })
    },
    [`POST ${base}/boards`]: (route) => {
      const input = route.request().postDataJSON() as ConnectBoard
      expect(input.name).toBe(payments.name)
      expect(input.workspaceGitLab).toEqual({ projectId: payments.id, revision: 1 })
      expect(input.gitlab).toBeUndefined()
      expect(input.settings?.baseBranch).toBe('trunk')
      return route.fulfill({ status: 201, json: { ...deploying, name: payments.name } })
    },
  })
  await signIn(page, `${base}/boards/new`)
  await page.getByRole('link', { name: '設定 GitLab', exact: true }).click()
  const skipTLSVerify = page.getByRole('checkbox', { name: '忽略 TLS 憑證驗證' })
  await expect(skipTLSVerify).toBeDisabled()
  await page.getByLabel('GitLab 實例網址').fill('https://gitlab.example.test')
  await expect(skipTLSVerify).not.toBeChecked()
  await skipTLSVerify.press('Space')
  await expect(skipTLSVerify).toBeChecked()
  await page.getByLabel('GitLab 群組（選填）').fill('commerce/platform')
  await page.getByLabel('包含子群組的專案').check()
  await page.getByLabel('驗證方式').selectOption('token')
  await page.getByLabel('GitLab Access Token', { exact: true }).fill('glpat-browser-test')
  await page.getByRole('button', { name: '儲存並查看專案' }).click()
  await expect(page.getByText('已接入其他工作區')).toBeVisible()
  await page.getByRole('button', { name: '載入更多' }).click()
  await expect(page.getByRole('button', { name: `選取 ${payments.path}` })).toBeVisible()
  await page.getByLabel('搜尋專案').fill('payments')
  await page.getByRole('button', { name: '搜尋', exact: true }).click()
  await expect(page.getByText('事件服務')).toHaveCount(0)

  await page.setViewportSize({ width: 390, height: 844 })
  await page.getByRole('link', { name: '編輯 GitLab 設定' }).click()
  await expect(skipTLSVerify).toBeChecked()
  await expect(page.getByLabel('GitLab Access Token', { exact: true })).toHaveValue('')
  await expect(page.getByPlaceholder('已設定')).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)
  await page.getByLabel('GitLab 實例網址').fill('https://other-gitlab.example.test')
  await expect(skipTLSVerify).not.toBeChecked()
  await page.goBack()
  await page.getByRole('button', { name: '載入更多' }).click()
  await page.getByRole('button', { name: `選取 ${payments.path}` }).click()
  await expect(page.getByRole('heading', { name: '建立看板' })).toBeFocused()
  await expect(page.getByLabel('搜尋專案')).toBeHidden()
  await expect(page.getByLabel('看板名稱')).toHaveValue(payments.name)
  await page.getByRole('button', { name: '更換專案' }).click()
  await expect(page.getByRole('heading', { name: 'GitLab 專案' })).toBeFocused()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)
  await page.getByRole('button', { name: `選取 ${payments.path}` }).click()
  await page.getByRole('button', { name: '接入並建立看板' }).click()
  await expect(page).toHaveURL(/\/boards\/payments$/)
})
