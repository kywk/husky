import react from '@vitejs/plugin-react'
import { defineConfig, loadEnv } from 'vite'

export default defineConfig(({ mode }) => {
  const { HUSKY_API_PROXY_TARGET } = loadEnv(mode, process.cwd(), 'HUSKY_')

  return {
    plugins: [react()],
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
