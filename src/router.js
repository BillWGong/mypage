import { createRouter, createWebHistory } from 'vue-router'
import HomeView from './views/HomeView.vue'
import NotFoundView from './views/NotFoundView.vue'

const EssaysView = () => import('./views/EssaysView.vue')
const EssayView = () => import('./views/EssayView.vue')
const GuestbookView = () => import('./views/GuestbookView.vue')
const PrivacyView = () => import('./views/PrivacyView.vue')
const CopyrightView = () => import('./views/CopyrightView.vue')
const VerifyView = () => import('./views/VerifyView.vue')
const AccountView = () => import('./views/AccountView.vue')
const OwnerView = () => import('./views/OwnerView.vue')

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
  { path: '/guestbook', name: 'guestbook', component: GuestbookView, props: { language: 'en' } },
  { path: '/guestbook/zh', name: 'guestbook-zh', component: GuestbookView, props: { language: 'zh' } },
  { path: '/privacy', name: 'privacy', component: PrivacyView, props: { language: 'en' } },
  { path: '/privacy/zh', name: 'privacy-zh', component: PrivacyView, props: { language: 'zh' } },
  { path: '/copyright', name: 'copyright', component: CopyrightView, props: { language: 'en' } },
  { path: '/copyright/zh', name: 'copyright-zh', component: CopyrightView, props: { language: 'zh' } },
  { path: '/verify', name: 'verify', component: VerifyView, props: { language: 'en' } },
  { path: '/verify/zh', name: 'verify-zh', component: VerifyView, props: { language: 'zh' } },
  { path: '/account', name: 'account', component: AccountView, props: { language: 'en' } },
  { path: '/account/zh', name: 'account-zh', component: AccountView, props: { language: 'zh' } },
  { path: '/owner', name: 'owner', component: OwnerView, props: { language: 'en' } },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: NotFoundView },
]

export function createSiteRouter(history = createWebHistory()) {
  const router = createRouter({
    history,
    routes,
    scrollBehavior(to, from, savedPosition) {
      if (to.hash === '#main') return { el: '#main', top: to.path === '/' ? 132 : 0, behavior: 'instant' }
      if (to.hash && typeof document !== 'undefined') {
        let id = to.hash.slice(1)
        try {
          id = decodeURIComponent(id)
        } catch {}
        const target = document.getElementById(id)
        if (target) {
          // Headings use readable (often Chinese) ids. Jumping to them works on
          // refresh, shared links and back/forward; the initial jump is instant.
          const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
          const initial = from.matched.length === 0
          return { el: target, top: 28, behavior: initial || reduced ? 'instant' : 'smooth' }
        }
      }
      // Saved scroll positions are only meaningful for routes without a
      // section anchor. Going back to a section must land on that section
      // again, not on wherever the page happened to be scrolled.
      if (savedPosition) return { ...savedPosition, behavior: 'instant' }
      if (!to.hash && from.matched.length && to.path === from.path) {
        // Clearing a section hash ("back to top") returns smoothly to the top.
        const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
        return { top: 0, behavior: reduced ? 'instant' : 'smooth' }
      }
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
