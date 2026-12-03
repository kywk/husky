import { readFileSync, writeFileSync } from 'node:fs'
import { preview } from 'vite'

const [fixture, apiAddress] = process.argv.slice(2)
const base = '/husky/'
const server = await preview({
  configFile: false,
  envFile: false,
  base,
  build: { outDir: `${fixture}/dist` },
  preview: {
    host: '127.0.0.1',
    port: 0,
    strictPort: true,
    https: {
      key: readFileSync(`${fixture}/tls/edge.key`),
      cert: readFileSync(`${fixture}/tls/edge.crt`),
    },
    proxy: {
      '^/husky/(?:api/v1/|auth/|healthz(?:\\?|$))': {
        target: `http://${apiAddress}`,
        rewrite: path => path.slice(base.length - 1),
      },
    },
  },
})
const { port } = server.httpServer.address()
writeFileSync(`${fixture}/husky-url`, `https://127.0.0.1:${port}${base}\n`)
