import { createApp, createSSRApp } from 'vue'
import App from './App.vue'
import { createSiteRouter } from './router'
import { initAnalytics } from './lib/insights'
import './style.css'

const container = document.querySelector('#app')
const prerendered = container.hasChildNodes()
const app = prerendered ? createSSRApp(App) : createApp(App)
const router = createSiteRouter()

// Register the tracker before the router starts its initial navigation.
initAnalytics(router)

// A tab left open across deploys can reference a retired hashed route chunk.
// Only retry client navigations, never reload a failing initial request.
if (import.meta.env.PROD) {
  const failedImports = new WeakSet()
  window.addEventListener('vite:preloadError', event => {
    if (event.payload instanceof Error) failedImports.add(event.payload)
  })
  router.onError((error, to, from) => {
    if (failedImports.has(error) && from.matched.length && navigator.onLine !== false) {
      window.location.assign(router.resolve(to.fullPath).href)
    }
  })
}

app.use(router)

router.isReady().then(() => {
  app.mount(container, prerendered)
})
