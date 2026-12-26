import { expect, test } from 'vitest'
import { lineView } from '../tests/fixtures'
import { requestFrom, snapshot, validate } from '../src/deploymentLineDraft'

test('目標改名同步更新階段與組版來源，送出時移除草稿欄位', () => {
  const data = lineView()
  const draft = snapshot(data)
  draft.targets[1].id = 'staging'
  draft.targets[1].environment = ' staging/Canary '
  const request = requestFrom(draft)
  expect(request.expectedRevision).toBe(data.revision)
  expect(request.targets[1]).toEqual({ id: 'staging', name: 'SIT', environment: 'staging/Canary' })
  expect(request.lines[0].stages[0].upstreamTargetId).toBe('staging')
  expect(request.lines[0].stages[1].targetId).toBe('staging')
  expect(data.targets[1].id).toBe('sit')
  expect(validate(request, data.releaseBatches)).toBeUndefined()
})

test('遺失目標時保留原引用供驗證，改為追蹤後清空引用', () => {
  const draft = snapshot(lineView())
  draft.targets.shift()
  expect(validate(requestFrom(draft), [])).toBe('請為 預設 / DEV 選擇有效的部署目標。')
  const stage = draft.lines[0].stages[0]
  stage.kind = 'tracking'
  expect(requestFrom(draft).lines[0].stages[0]).toMatchObject({ targetId: undefined, upstreamTargetId: undefined })
  expect(validate(requestFrom(draft), [])).toBe('dev 在預設線的用途須為「部署」。')
})

test('重複識別碼依第二次出現的順序回報，修正後仍檢查循環', () => {
  const input = requestFrom(snapshot(lineView()))
  const [dev, sit] = input.targets
  input.targets.push(sit, dev)
  expect(validate(input, [])).toBe('目標識別碼重複：sit。')
  input.targets.splice(3)
  input.lines[0].stages[2].upstreamTargetId = 'dev'
  expect(validate(input, [])).toBe('組版來源形成循環。請調整目標之間的組版來源。')
})

test('非預設線批次必須先驗收再發版，其他線的同名階段無法替代', () => {
  const data = lineView()
  const input = requestFrom(snapshot(data))
  const batch = { ...data.releaseBatches[0], lineId: 'patch' }
  const line = { ...input.lines[0], id: 'patch', stages: [...input.lines[0].stages] }
  input.lines.push(line)
  expect(validate(input, [batch])).toBeUndefined()
  line.stages.reverse()
  expect(validate(input, [batch])).toBe(`release/${batch.releaseKey} 的驗收階段須排在正式發版階段之前。`)
})
