import fs from 'node:fs'
import path from 'node:path'
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { essayFiles, loadEssays } from './scripts/essays.js'

const virtualId = 'virtual:essays'
const resolvedVirtualId = '\0' + virtualId

function essaysContent() {
  return {
    name: 'essays-content',
    resolveId(id) {
      if (id === virtualId) return resolvedVirtualId
    },
    load(id) {
      if (id !== resolvedVirtualId) return
      for (const file of essayFiles()) this.addWatchFile(file)
      const { essays, indexHead } = loadEssays()
      return `export const essays = ${JSON.stringify(essays)}\nexport const essaysIndexHead = ${JSON.stringify(indexHead)}\n`
    },
  }
}

function essaysRoutes() {
  return {
    name: 'essays-routes',
    configureServer(server) {
      server.middlewares.use((request, response, next) => {
        const url = request.url?.split('?')[0]
        if (!url?.endsWith('.md')) return next()

        const essay = loadEssays().essays.find((item) => item.markdownPath === url)
        if (!essay) return next()

        response.setHeader('Content-Type', 'text/markdown; charset=utf-8')
        response.end(essay.raw)
      })
    },
    configurePreviewServer(server) {
      const outDir = path.resolve(server.config.root, server.config.build.outDir)
      server.middlewares.use((request, response, next) => {
        const url = request.url?.split('?')[0]
        if (!url || path.extname(url)) return next()

        const file = path.join(outDir, decodeURIComponent(url), 'index.html')
        if (file.startsWith(outDir + path.sep) && fs.existsSync(file)) {
          request.url = `${url.replace(/\/$/, '')}/index.html`
        }
        next()
      })
    },
  }
}

export default defineConfig({
  plugins: [vue(), essaysContent(), essaysRoutes()],
  base: process.env.VITE_BASE_PATH || '/',
})
