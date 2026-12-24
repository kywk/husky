import { expect, test } from 'vitest'
import type { Flow, Port, Step, Version } from '../src/plugins/api'
import {
  brokenReference, categoryOf, firstIncomplete, latestVersions, placeStep, stepSummary, swapGroups,
} from '../src/plugins/flowModel'

const json = (name: string, required = true): Port => ({ name, mediaType: 'application/json', required })
function version(id: string, extra: Partial<Version> = {}, schema: Partial<Version['schema']> = {}): Version {
  return {
    id, versionId: id, templateId: id, version: '1.0.0', name: id, displayName: id, category: 'custom', yaml: '',
    status: 'published', ...extra,
    schema: {
      parameters: {}, inputs: { source: 'none', artifacts: 'none', upstream: [] }, outputs: [],
      runtime: { imageId: 'image' }, ...schema,
    },
  }
}
const step = (id: string, versionId = id, extra: Partial<Step> = {}): Step =>
  ({ id, versionId, enabled: true, overrides: {}, onError: 'continue', ...extra })
const scan = version('scan', {}, {
  outputs: [json('report')],
  parameters: { level: { type: 'string', label: '等級', default: 'high', overridable: true },
    score: { type: 'integer', label: '門檻', default: 80, overridable: true } },
  completion: { check: { parameter: 'score' } },
})
const mail = version('mail', {}, { inputs: { source: 'none', artifacts: 'none', upstream: [json('scan')] } })
const find = (s: Step) => [scan, mail].find((v) => v.versionId === s.versionId)
const bound = step('mail', 'mail', { bindings: [{ input: 'scan', stepId: 'scan', output: 'report' }] })
const groups: Flow['groups'] = [{ id: 'g1', steps: [step('scan')] }, { id: 'g2', steps: [bound] }]

test('搬移會移除空組，加入末端會另建一組', () => {
  expect(placeStep(groups, bound, 0, 'new')).toEqual([{ id: 'g1', steps: [step('scan'), bound] }])
  expect(placeStep(groups, step('extra'), 2, 'new').map((g) => g.id)).toEqual(['g1', 'g2', 'new'])
  expect(placeStep(groups, step('scan'), -1, 'new')).toEqual([groups[1]])
  expect(placeStep(groups, { ...step('scan'), enabled: false }, 0, 'new')[0].steps[0].enabled).toBe(false)
})

test('引用須來自前組已啟用且型別相符的輸出', () => {
  expect(brokenReference(groups, find)).toBeUndefined()
  expect(brokenReference(swapGroups(groups, 0, 1), find)?.id).toBe('mail')
  expect(brokenReference(placeStep(groups, bound, 0, 'new'), find)?.id).toBe('mail')
  expect(brokenReference([{ id: 'g1', steps: [step('scan', 'scan', { enabled: false })] }, groups[1]], find)?.id).toBe('mail')
})

test('找出缺少必要輸入的啟用步驟', () => {
  const loose = { ...bound, bindings: [] }
  expect(firstIncomplete(groups, find)).toBeUndefined()
  expect(firstIncomplete([groups[0], { id: 'g2', steps: [loose] }], find)).toEqual({ step: loose, inputs: ['scan'] })
  expect(firstIncomplete([{ id: 'g2', steps: [{ ...loose, enabled: false }] }], find)).toBeUndefined()
})

test('節點摘要優先顯示門檻，並依覆寫、看板預設、範本取值', () => {
  expect(stepSummary(step('scan'), scan)).toBe('建議 ≥ 80 分')
  expect(stepSummary(step('scan'), scan, { score: 75 })).toBe('建議 ≥ 75 分')
  expect(stepSummary(step('scan', 'scan', { overrides: { score: 0 } }), scan, { score: 75 })).toBe('建議 ≥ 0 分')
  expect(stepSummary(step('mail'), mail)).toBe('缺少輸入 scan')
  expect(stepSummary(step('scan', 'scan', { enabled: false }), scan)).toBe('已停用')
})

test('每個範本取最新已發布版本，並依數字比較版號', () => {
  const list = [
    version('a9', { templateId: 'a', version: '1.9.0' }), version('a10', { templateId: 'a', version: '1.10.0' }),
    version('a11', { templateId: 'a', version: '1.11.0', status: 'disabled' }), version('b', { status: 'disabled' }),
  ]
  expect(latestVersions(list).map((v) => v.versionId)).toEqual(['a10', 'b'])
})

test('分類轉為圖示與中文名稱，保留自訂中文分類', () => {
  expect(categoryOf('security')).toEqual({ tone: 'scan', label: '安全檢查' })
  expect(categoryOf('文件')).toEqual({ tone: 'doc', label: '文件' })
  expect(categoryOf('custom').label).toBe('自訂')
})
