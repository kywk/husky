import { afterEach, describe, expect, test, vi } from 'vitest'
import type { Locale } from '../src/i18n'
import { plural } from '../src/i18n'

const files = import.meta.glob<Record<string, Record<string, unknown>>>(['../src/i18n/*.ts', '!../src/i18n/index.ts', '../demo/text.ts'], { eager: true })
const tables = Object.entries(files).flatMap(([file, module]) => Object.values(module).map(table => [file, table] as const))

function read(table: Record<string, unknown>, locale: Locale) {
  vi.stubGlobal('window', { dogstackLocale: { value: locale } })
  const flat: Record<string, string> = {}
  const add = (key: string, value: unknown) => {
    if (typeof value === 'function') flat[key] = value(...Array.from({ length: value.length }, (_, index) => `<${index}>`))
    else if (typeof value === 'string') flat[key] = value
    else for (const [name, item] of Object.entries(value as object)) add(`${key}.${name}`, item)
  }
  for (const [key, value] of Object.entries(table)) add(key, value)
  return flat
}

afterEach(() => vi.unstubAllGlobals())

describe.each(tables)('%s', (_, table) => {
  const zh = read(table, 'zh-TW')
  const en = read(table, 'en')
  test('兩種語言的鍵相同且都有內容', () => {
    expect(Object.keys(en)).toEqual(Object.keys(zh))
    expect(Object.entries({ ...zh, ...en }).filter(([, value]) => !value.trim())).toEqual([])
  })
  test('英文沒有殘留中文、全形標點或未代入的參數', () => {
    expect(Object.entries(en).filter(([, value]) => /[\p{Script=Han}\u3000-\u303f\uff01-\uff5e]|\{[\d?]/u.test(value))).toEqual([])
  })
  test('兩種語言使用相同的參數', () => {
    const used = (value: string) => [...new Set(value.match(/<\d>/g))].sort()
    // 中文的量詞不依數量變化，數字由畫面另外顯示。
    expect(Object.keys(zh).filter(key => !key.endsWith('Unit') && used(zh[key]).join() !== used(en[key]).join())).toEqual([])
  })
})

test('英文數量分單複數', () => {
  vi.stubGlobal('window', { dogstackLocale: { value: 'en' } })
  expect([0, 1, 1200].map(count => plural(count, 'card', 'cards'))).toEqual(['0 cards', '1 card', '1,200 cards'])
})

// 比對外部分類用的樣式，以及建立資料時送往後端的預設名稱，維持原文。
const keep = [/^\s*\[\/.*\/i, '/, /name: '(預設|正式發版|追蹤)'/, /'繁體中文'/]

test('介面文字都放在對照表', () => {
  const sources = import.meta.glob<string>(['../src/**/*.{ts,tsx}', '!../src/i18n/**', '../demo/main.tsx'], { eager: true, query: '?raw', import: 'default' })
  expect(Object.keys(sources).length).toBeGreaterThan(50)
  const found = Object.entries(sources).flatMap(([file, source]) => source
    .replace(/\/\*[^]*?\*\//g, '').split('\n').map(line => line.replace(/(^|\s)\/\/ .*$/, ''))
    .filter(line => /\p{Script=Han}/u.test(line) && !keep.some(pattern => pattern.test(line)))
    .map(line => `${file}: ${line.trim()}`))
  expect(found).toEqual([])
})
