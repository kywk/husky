import { expect, test } from 'vitest'
import { ApiError } from '../src/api'
import { describeSuccessBranchOverlap } from '../src/successBranchOverlap'

const details = { targetId: 'a', branch: 'ok', otherTargetId: 'b', otherBranch: 'ok/b' }
const code = 'success_branch_overlap'

test('顯示兩端名稱，只標記草稿仍衝突的目標', () => {
  expect(describeSuccessBranchOverlap(new ApiError(409, '', code, details), [
    { id: 'a', name: ' 開發 ', environment: 'DEV', successBranch: ' ok ' },
    { id: 'b', name: 'b', environment: 'SIT', successBranch: 'fixed' },
  ])).toEqual({
    message: '部署目標「開發（a）」的成功部署分支「ok」與「b」的分支「ok/b」衝突。請改用不同路徑的分支名稱。',
    targetIds: ['a'],
  })
})

test('忽略非 API 錯誤、其他錯誤碼與不完整明細', () => {
  for (const error of [{ code, details }, new ApiError(409, '', 'other', details),
    new ApiError(409, '', code), new ApiError(409, '', code, { ...details, branch: null })]) {
    expect(describeSuccessBranchOverlap(error, [])).toBeUndefined()
  }
})
