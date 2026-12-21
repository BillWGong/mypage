import { createRouter, createWebHistory } from 'vue-router'
import { auth, fetchMe, setUnauthorizedHandler } from './api'

const routes = [
  { path: '/login', name: 'login', component: () => import('./views/LoginView.vue'), meta: { public: true } },
  { path: '/', name: 'overview', component: () => import('./views/OverviewView.vue') },
  { path: '/analytics', name: 'analytics', component: () => import('./views/AnalyticsView.vue') },
  { path: '/visitors', name: 'visitors', component: () => import('./views/VisitorsView.vue') },
  { path: '/verification', name: 'verifications', component: () => import('./views/VerificationView.vue') },
  { path: '/engagement/likes', name: 'likes', component: () => import('./views/LikesView.vue') },
  { path: '/engagement/comment-likes', name: 'comment-likes', component: () => import('./views/CommentLikesView.vue') },
  { path: '/engagement/comments', name: 'comments', component: () => import('./views/CommentsView.vue') },
  { path: '/engagement/guestbook', name: 'guestbook', component: () => import('./views/GuestbookView.vue') },
  { path: '/engagement/moderation', name: 'moderation', component: () => import('./views/ModerationView.vue') },
  { path: '/engagement/reports', name: 'reports', component: () => import('./views/ReportsView.vue') },
  { path: '/email', name: 'email', component: () => import('./views/EmailView.vue') },
  { path: '/email/templates', name: 'templates', component: () => import('./views/TemplatesView.vue') },
  { path: '/email/compose', name: 'compose', component: () => import('./views/ComposeView.vue') },
  { path: '/mail', name: 'mail', component: () => import('./views/MailView.vue') },
  { path: '/settings', name: 'settings', component: () => import('./views/SettingsView.vue') },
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
