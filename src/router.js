import { createRouter, createWebHistory } from 'vue-router'
import HomeView from './views/HomeView.vue'
import NotFoundView from './views/NotFoundView.vue'

const EssaysView = () => import('./views/EssaysView.vue')
const EssayView = () => import('./views/EssayView.vue')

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
  const router = createRouter({
    history,
    routes,
    scrollBehavior(to, from, savedPosition) {
      if (savedPosition) return { ...savedPosition, behavior: 'instant' }
      if (to.hash === '#main') return { el: '#main', top: to.path === '/' ? 132 : 0, behavior: 'instant' }
      return { top: 0, behavior: 'instant' }
    },
  })

  // Also runs when Vue reuses EssayView for a different slug or language.
  router.beforeResolve(async (to) => {
    if (to.name !== 'essay-en' && to.name !== 'essay-zh') return
    const { prepareEssay } = await import('./lib/essays')
    await prepareEssay(to.params.slug, to.name === 'essay-zh' ? 'zh' : 'en')
  })
  return router
}
