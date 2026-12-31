import { expect, test } from 'vitest'
import { i18n, labels, serverText, t } from '../src/i18n'

// 語言包的檔案、鍵、參數與複數由 scripts/dogstack-i18n-check.mjs 檢查。

test('英文語言包沒有殘留中文或全形標點', () => {
  const pack = import.meta.glob<Record<string, string | object>>('../locales/en/*.json', { eager: true, import: 'default' })
  expect(Object.keys(pack).length).toBeGreaterThan(10)
  const found = Object.entries(pack).flatMap(([file, entries]) => Object.entries(entries)
    .filter(([, value]) => /[\p{Script=Han}\u3000-\u303f\uff01-\uff5e]/u.test(JSON.stringify(value)))
    .map(([key]) => `${file} ${key}`))
  expect(found).toEqual([])
})

const sources = import.meta.glob<string>(['../src/**/*.{ts,tsx}', '../demo/main.tsx'], { eager: true, query: '?raw', import: 'default' })
const lines = Object.entries(sources).filter(([file]) => !file.endsWith('.d.ts')).flatMap(([file, source]) => source
  .replace(/\/\*[^]*?\*\//g, '').split('\n').map(line => [file, line.replace(/(^|\s)\/\/ .*$/, '')] as const))

test('介面文字都放在語言包', () => {
  expect(Object.keys(sources).length).toBeGreaterThan(50)
  // 比對外部分類用的樣式，以及建立資料時送往後端的預設名稱，維持原文。
  const keep = [/^\s*\[\/.*\/i, '/, /name: '(預設|正式發版|追蹤)'/]
  expect(lines.filter(([, line]) => /\p{Script=Han}/u.test(line) && !keep.some(pattern => pattern.test(line)))).toEqual([])
})

test('程式沒有針對特定語言的判斷', () => {
  // packs.ts 指定隨主程式載入的預設語言，flowModel 以固定規則排序版本。
  expect(lines.filter(([file, line]) => /['"](zh|en)(-\w+)?['"]/.test(line)
    && !file.endsWith('/i18n/packs.ts') && !line.includes('localeCompare('))).toEqual([])
})

test('labels 以代碼對應名稱，未知代碼沒有值', () => {
  const names: Record<string, string> = labels('flows.triggers')
  expect(Object.keys(names)).toContain('manual')
  expect(names.manual).toBe(t('flows.triggers.manual'))
  expect(names.unknown).toBeUndefined()
})

test('切換語言後依該語言處理單複數與後端訊息', async () => {
  expect(i18n.server('artifact_expired', {}, '附件保存期限已到。')).toBe('附件保存期限已到。')
  await i18n.set('en')
  expect([0, 1, 1200].map(count => t('overview.branchCount', { count }))).toEqual(['0 branches', '1 branch', '1,200 branches'])
  expect(i18n.server('artifact_expired', {}, '附件保存期限已到。')).toBe('This attachment has expired.')
  expect(i18n.server('unknown_code', {}, '原文')).toBe('原文')
  expect(serverText({ reason: '等待 UAT', reasonCode: 'upstream_busy', reasonParams: { target: 'UAT' } })).toBe('Waiting for UAT')
  expect(serverText({ reason: '舊資料' })).toBe('舊資料')
  expect(serverText({})).toBe('')
  await i18n.set('zh-TW')
})
