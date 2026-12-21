import { createRouter, createWebHistory } from 'vue-router'
import { auth, fetchMe, setUnauthorizedHandler } from './api'

const routes = [
  { path: '/login', name: 'login', component: () => import('./views/LoginView.vue'), meta: { public: true } },
  { path: '/', name: 'overview', component: () => import('./views/OverviewView.vue') },
  { path: '/analytics', name: 'analytics', component: () => import('./views/AnalyticsView.vue') },
  { path: '/engagement/likes', name: 'likes', component: () => import('./views/LikesView.vue') },
  { path: '/engagement/comments', name: 'comments', component: () => import('./views/CommentsView.vue') },
  { path: '/engagement/guestbook', name: 'guestbook', component: () => import('./views/GuestbookView.vue') },
  { path: '/engagement/moderation', name: 'moderation', component: () => import('./views/ModerationView.vue') },
  { path: '/engagement/reports', name: 'reports', component: () => import('./views/ReportsView.vue') },
  { path: '/system', name: 'system', component: () => import('./views/SystemView.vue') },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

router.beforeEach(async (to) => {
  if (to.meta.public) {
    if (!auth.loaded) await fetchMe()
    return auth.user ? { name: 'overview' } : true
  }
  if (!auth.loaded) await fetchMe()
  if (!auth.user) {
    return { name: 'login', query: to.fullPath && to.fullPath !== '/' ? { redirect: to.fullPath } : undefined }
  }
  return true
})

setUnauthorizedHandler(() => {
  if (router.currentRoute.value.name !== 'login') {
    router.replace({ name: 'login', query: { redirect: router.currentRoute.value.fullPath } })
  }
})

export default router
