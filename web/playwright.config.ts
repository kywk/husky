import { defineConfig } from '@playwright/test'

const subpath = process.env.HUSKY_PLAYWRIGHT_SUBPATH === '1'
const port = subpath ? 4183 : 4179
const baseURL = `http://127.0.0.1:${port}`
const basePath = subpath ? '/husky/' : '/'

export default defineConfig({
  testDir: './tests',
  use: {
    baseURL,
    channel: process.env.PLAYWRIGHT_CHROMIUM_CHANNEL,
    viewport: { width: 1440, height: 900 },
  },
  webServer: {
    command: `npm run dev -- --port ${port} --strictPort --bypass-lock --base=${basePath}`,
    url: baseURL + basePath,
  },
})
