import { createSSRApp } from 'vue'
import { createMemoryHistory } from 'vue-router'
import { renderToString } from 'vue/server-renderer'
import App from './App.vue'
import { createSiteRouter } from './router'

export async function render(url) {
  const app = createSSRApp(App)
  const router = createSiteRouter(createMemoryHistory())

  app.use(router)
  await router.push(url)
  await router.isReady()

  return renderToString(app)
}
