import { createApp } from 'vue'
import App from './App.vue'
import router from './router'
import { initLocale } from './i18n'
import { applyTheme, readTheme } from './theme'
import './style.css'

applyTheme(readTheme())
initLocale()
createApp(App).use(router).mount('#app')
