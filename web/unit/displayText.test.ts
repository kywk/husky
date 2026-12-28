import { expect, test } from 'vitest'
import { compactId, shortName } from '../src/displayText'

test('只縮短 UUID，保留單號、SHA 與前後文字', () => {
  expect(compactId('組版 1b4e28ba-2fa1-11d2-883f-0016d3cca427 完成')).toBe('組版 1b4e28ba... 完成')
  expect(compactId('COM-248')).toBe('COM-248')
  expect(compactId(null)).toBe('')
})

test('超過 32 字才截斷，不切斷由代理對組成的字元', () => {
  expect(shortName('服'.repeat(32))).toBe('服'.repeat(32))
  expect(shortName('🚀'.repeat(33))).toBe('🚀'.repeat(29) + '...')
})
