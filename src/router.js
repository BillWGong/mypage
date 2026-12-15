import { createRouter, createWebHistory } from 'vue-router'
import HomeView from './views/HomeView.vue'
import EssaysView from './views/EssaysView.vue'
import EssayView from './views/EssayView.vue'
import NotFoundView from './views/NotFoundView.vue'

export const routes = [
  { path: '/', name: 'home', component: HomeView },
  { path: '/essays', name: 'essays', component: EssaysView },
  {
    path: '/essays/:slug',
    name: 'essay-en',
    component: EssayView,
    props: (route) => ({ slug: route.params.slug, language: 'en' }),
  },
  {
    path: '/essays/:slug/zh',
    name: 'essay-zh',
    component: EssayView,
    props: (route) => ({ slug: route.params.slug, language: 'zh' }),
  },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: NotFoundView },
]

export function createSiteRouter(history = createWebHistory()) {
  return createRouter({
    history,
    routes,
    scrollBehavior(to, from, savedPosition) {
      if (savedPosition) return { ...savedPosition, behavior: 'instant' }
      if (to.hash === '#main') return { el: '#main', top: to.path === '/' ? 132 : 0, behavior: 'instant' }
      return { top: 0, behavior: 'instant' }
    },
  })
}
