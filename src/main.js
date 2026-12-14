import { createApp, createSSRApp } from 'vue'
import App from './App.vue'
import { createSiteRouter } from './router'
import './style.css'

const container = document.querySelector('#app')
const prerendered = container.hasChildNodes()
const app = prerendered ? createSSRApp(App) : createApp(App)
const router = createSiteRouter()

app.use(router)

router.isReady().then(() => {
  app.mount(container, prerendered)
})
