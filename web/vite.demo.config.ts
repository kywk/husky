import { fileURLToPath } from 'node:url'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

const demo = (file: string) => fileURLToPath(new URL('./demo/' + file, import.meta.url))

export default defineConfig({
  root: demo(''),
  publicDir: '../public',
  base: './',
  define: { 'import.meta.env.VITE_SIDEBAR_KEY': JSON.stringify('husky.demo.sidebar') },
  plugins: [react()],
  resolve: {
    alias: {
      './transport': demo('transport.ts'),
      './control-center-fixture': demo('fixture.ts'),
    },
  },
  build: { modulePreload: { polyfill: false } },
})
