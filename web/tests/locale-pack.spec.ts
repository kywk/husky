import { execFileSync } from 'node:child_process'
import { cpSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { expect, test } from '@playwright/test'
import { createServer } from 'vite'
import type { ViteDevServer } from 'vite'
import { fixtureResponse } from './control-center-pages-fixture'

const web = fileURLToPath(new URL('..', import.meta.url))
let site: string
let server: ViteDevServer

const read = (path: string) => JSON.parse(readFileSync(join(site, path), 'utf8'))
const write = (path: string, value: unknown) => writeFileSync(join(site, path), JSON.stringify(value))

// 在副本加入由英文產生的假語言，只新增語言包並在頁面列出，不改程式。
test.beforeAll(async () => {
  site = mkdtempSync(join(tmpdir(), 'husky-locale-'))
  for (const name of ['src', 'locales', 'public', 'index.html', 'vite.config.ts', 'vite.locales.ts', 'tsconfig.json']) cpSync(join(web, name), join(site, name), { recursive: true })
  symlinkSync(join(web, 'node_modules'), join(site, 'node_modules'))
  const mark = (value: string | object): unknown => typeof value === 'string' ? `[${value}]`
    : Object.fromEntries(Object.entries(value).map(([key, text]) => [key, mark(text)]))
  mkdirSync(join(site, 'locales/en-XA'))
  for (const file of readdirSync(join(site, 'locales/en'))) write(`locales/en-XA/${file}`, mark(read(`locales/en/${file}`)))
  const manifest = read('locales/manifest.json')
  manifest.locales.push({ tag: 'en-XA', name: '[Test]' })
  write('locales/manifest.json', manifest)
  const page = join(site, 'index.html')
  writeFileSync(page, readFileSync(page, 'utf8').replace('data-locales="zh-TW en"', 'data-locales="zh-TW en en-XA"'))
  server = await createServer({ root: site, configFile: join(site, 'vite.config.ts'), cacheDir: join(site, '.vite'), logLevel: 'error',
    server: { port: 0, fs: { strict: false } } })
  await server.listen()
})

test.afterAll(async () => {
  await server?.close()
  if (site) rmSync(site, { recursive: true, force: true })
})

test('新增一種語言只需要語言包，不改程式', async ({ page }) => {
  execFileSync(process.execPath, [join(web, 'scripts/dogstack-i18n-check.mjs'), join(site, 'locales'), '--html', join(site, 'index.html')])
  await page.route('**/api/v1/**', route => route.fulfill(fixtureResponse(new URL(route.request().url()))))
  await page.goto(server.resolvedUrls!.local[0])
  await page.getByRole('button', { name: '更多功能' }).click()
  await page.getByRole('button', { name: '[Test]' }).click()
  await expect(page.getByRole('heading', { name: '[Environment overview]' })).toBeVisible()
  await expect(page.getByRole('group', { name: '[Language]' }).getByRole('button')).toHaveText(['繁體中文', 'English', '[Test]'])
  await expect(page.locator('html')).toHaveAttribute('lang', 'en-XA')
  await page.reload()
  await expect(page.getByRole('heading', { name: '[Environment overview]' })).toBeVisible()
})
