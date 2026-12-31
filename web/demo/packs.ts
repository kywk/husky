import type { Pack } from '../src/i18n/dogstack-i18n'

// 取代 src/i18n/packs.ts，另外包含展示站的 demo.json。預設語言隨主程式載入，其他語言各自一個檔案，選用時才下載。
const bundled = import.meta.glob<Pack[string]>(['../locales/zh-TW/*.json'], { eager: true, import: 'default' })
const files = import.meta.glob<Pack[string]>(['../locales/*/*.json', '!**/zh-TW/*.json'], { import: 'default' })

const namespace = (path: string) => path.slice(path.lastIndexOf('/') + 1, -'.json'.length)

export const initial = {
  tag: 'zh-TW',
  pack: Object.fromEntries(Object.entries(bundled).map(([path, entries]) => [namespace(path), entries])) as Pack,
}

export async function load(tag: string): Promise<Pack> {
  const found = Object.entries(files).filter(([path]) => path.includes(`/locales/${tag}/`))
  return Object.fromEntries(await Promise.all(found.map(async ([path, read]) => [namespace(path), await read()] as const)))
}
