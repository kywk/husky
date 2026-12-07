import { expect, test } from '@playwright/test'
import type { GovernancePolicy } from '../src/governanceContracts'
import { base, mockApi, signIn } from './fixtures'

const policy: GovernancePolicy = {
  boardId: 'payments', revision: 1, requireSecondApprover: false, secondApproverForced: false,
}

test('接入設定可開啟雙人規則', async ({ page }) => {
  let saved: unknown
  await mockApi(page, {
    'PUT /boards/payments/governance': (route) => {
      saved = route.request().postDataJSON()
      return route.fulfill({ json: { ...policy, revision: 2, requireSecondApprover: true } })
    },
  })
  await signIn(page, `${base}/settings`)

  const toggle = page.getByRole('checkbox', { name: '核准者不得為發版者' })
  const save = page.getByRole('button', { name: '儲存治理設定' })
  await expect(toggle).not.toBeChecked()
  await expect(save).toBeDisabled()
  await toggle.check()
  await save.click()
  await expect(page.getByText('已儲存發版治理設定。')).toBeVisible()
  await expect(toggle).toBeChecked()
  expect(saved).toEqual({ expectedRevision: 1, requireSecondApprover: true })
})

test('部署層強制時開關停用並說明原因', async ({ page }) => {
  await mockApi(page, {
    'GET /boards/payments/governance': (route) => route.fulfill({ json: { ...policy, secondApproverForced: true } }),
  })
  await signIn(page, `${base}/settings`)

  const toggle = page.getByRole('checkbox', { name: '核准者不得為發版者' })
  await expect(toggle).toBeChecked()
  await expect(toggle).toBeDisabled()
  await expect(page.getByText('部署設定要求所有看板啟用雙人規則，無法在看板關閉。')).toBeVisible()
  await expect(page.getByRole('button', { name: '儲存治理設定' })).toHaveCount(0)
})
