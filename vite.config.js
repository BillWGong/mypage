import fs from 'node:fs'
import path from 'node:path'
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { SITE_URL, essayFiles, loadEssays } from './scripts/essays.js'
import { qrSvg } from './scripts/qr.js'

const virtualId = 'virtual:essays'
const resolvedVirtualId = '\0' + virtualId

const editionPrefix = 'virtual:edition/'

function essaysContent() {
  const editions = new Map()
  return {
    name: 'essays-content',
    resolveId(id) {
      if (id === virtualId) return resolvedVirtualId
      if (id.startsWith(editionPrefix)) return '\0' + id
    },
    load(id) {
      if (editions.has(id)) {
        for (const file of essayFiles()) this.addWatchFile(file)
        return editions.get(id)
      }
      if (id !== resolvedVirtualId) return
      for (const file of essayFiles()) this.addWatchFile(file)
      const { essays, indexHead } = loadEssays()
      // Only the selected edition needs rendered prose, clipboard text and SEO.
      // Raw Markdown is already emitted as a static file by the prerender step.
      const summaries = []
      const loaders = []
      editions.clear()
      for (const { html, copyText, raw, head, ...summary } of essays) {
        const moduleId = editionPrefix + summary.path.slice(1)
        editions.set('\0' + moduleId, `export default ${JSON.stringify({ html, copyText, head })}`)
        summaries.push(summary)
        loaders.push(`${JSON.stringify(summary.path)}: () => import(${JSON.stringify(moduleId)})`)
      }
      return [
        `export const essays = ${JSON.stringify(summaries)}`,
        `export const essaysIndexHead = ${JSON.stringify(indexHead)}`,
        `export const editions = { ${loaders.join(',')} }`,
      ].join('\n')
    },
  }
}

function essaysRoutes() {
  return {
    name: 'essays-routes',
    configureServer(server) {
      server.middlewares.use((request, response, next) => {
        const url = request.url?.split('?')[0]
        // QR codes are written next to each prerendered essay at build time;
        // serve them on the fly during development.
        if (url?.endsWith('/qr.svg')) {
          const essay = loadEssays().essays.find((item) => `${item.path}/qr.svg` === url)
          if (!essay) return next()
          response.setHeader('Content-Type', 'image/svg+xml; charset=utf-8')
          response.end(qrSvg(`${SITE_URL}${essay.path}`))
          return
        }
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
          return next()
        }
        // Match static hosting (Vercel): unknown routes serve the prerendered 404 page.
        const notFound = path.join(outDir, '404.html')
        if (!path.extname(url) && fs.existsSync(notFound)) {
          response.statusCode = 404
          response.setHeader('Content-Type', 'text/html; charset=utf-8')
          fs.createReadStream(notFound).pipe(response)
          return
        }
        next()
      })
    },
  }
}

export default defineConfig(({ isSsrBuild }) => ({
  // Every SFC uses the Composition API; leave legacy component options out of Vue.
  define: { __VUE_OPTIONS_API__: false },
  build: {
    manifest: !isSsrBuild,
    target: ['chrome70', 'es2019'],
    // Retain media queries and declarations understood by older Chromium WebViews.
    cssTarget: ['chrome70', 'edge111', 'firefox114', 'safari16.4', 'ios16.4'],
  },
  plugins: [vue(), essaysContent(), essaysRoutes()],
  base: process.env.VITE_BASE_PATH || '/',
}))
