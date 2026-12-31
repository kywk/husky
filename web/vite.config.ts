import react from '@vitejs/plugin-react'
import { defineConfig, loadEnv } from 'vite'
import { localeChunk } from './vite.locales.ts'

export default defineConfig(({ mode }) => {
  const { HUSKY_API_PROXY_TARGET } = loadEnv(mode, process.cwd(), 'HUSKY_')

  return {
    plugins: [react()],
    build: {
      rolldownOptions: {
        output: {
          // 框架版本少變動，獨立成檔後每次發版只需重新下載應用程式碼。
          codeSplitting: {
            groups: [localeChunk, { name: 'vendor', test: /node_modules[\\/](react|react-dom|react-router|scheduler|@tanstack)[\\/]/ }],
          },
        },
      },
    },
    server: {
      host: '127.0.0.1',
      proxy: HUSKY_API_PROXY_TARGET
        ? {
            '/api/v1': { target: HUSKY_API_PROXY_TARGET, changeOrigin: true },
            '/auth': { target: HUSKY_API_PROXY_TARGET, changeOrigin: true },
          }
        : undefined,
    },
  }
})
