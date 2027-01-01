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
  scrollToInitialHash(prerendered)
})

// Vue replaces the v-html article body during hydration, so a section link
// followed on first load points at a node that no longer exists by the time
// the router asks the browser to scroll. Re-apply the initial anchor after
// the hydrated DOM is in place (and after the layout has settled).
function scrollToInitialHash(prerendered) {
  if (!prerendered || typeof window === 'undefined') return
  const hash = window.location.hash
  if (!hash || hash === '#main') return
  let id = hash.slice(1)
  try {
    id = decodeURIComponent(id)
  } catch {}
  const target = document.getElementById(id)
  if (!target) return
  requestAnimationFrame(() => {
    const current = document.getElementById(id)
    if (!current) return
    window.scrollTo({
      top: Math.max(0, current.getBoundingClientRect().top + window.scrollY - 28),
      left: 0,
      behavior: 'instant',
    })
  })
}
