<script setup>
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import Cover from './Cover.vue'
import PageIcon from './PageIcon.vue'
import SiteStats from './SiteStats.vue'
import ThemeSwitcher from './ThemeSwitcher.vue'
import { routeLanguage, t } from '../lib/i18n'

const route = useRoute()
const inEssays = computed(() => route.path === '/essays' || route.path.startsWith('/essays/'))
const inGuestbook = computed(() => route.path === '/guestbook' || route.path === '/guestbook/zh')
const lang = computed(() => routeLanguage(route))
const guestbookPath = computed(() => (lang.value === 'zh' ? '/guestbook/zh' : '/guestbook'))
const privacyPath = computed(() => (lang.value === 'zh' ? '/privacy/zh' : '/privacy'))
const copyrightPath = computed(() => (lang.value === 'zh' ? '/copyright/zh' : '/copyright'))
const accountPath = computed(() => (lang.value === 'zh' ? '/account/zh' : '/account'))
</script>

<template>
  <a class="skip-link" href="#main">Skip to content</a>
  <div class="page" :class="{ home: route.path === '/' }">
    <Cover v-if="route.path === '/'" />
    <header v-else class="masthead">
      <RouterLink class="wordmark" to="/" aria-label="BillW Gong, home">billw<span>.</span></RouterLink>
      <div class="masthead-tools">
        <nav class="site-nav" aria-label="Primary">
          <RouterLink to="/essays" :aria-current="inEssays ? 'page' : undefined">Essays</RouterLink>
          <RouterLink :to="guestbookPath" :aria-current="inGuestbook ? 'page' : undefined">{{ t(lang, 'nav.guestbook') }}</RouterLink>
        </nav>
        <ThemeSwitcher />
      </div>
    </header>

    <main id="main" tabindex="-1">
      <slot />
    </main>

    <footer class="site-footer">
      <span>© {{ new Date().getFullYear() }} BillW Gong</span>
      <SiteStats />
      <span class="build-credit" lang="en">Proudly built with Vue 3 and Vite.</span>
      <span class="footer-links">
        <RouterLink :to="copyrightPath">{{ t(lang, 'footer.copyright') }}</RouterLink>
        <RouterLink :to="privacyPath">{{ t(lang, 'footer.privacy') }}</RouterLink>
        <a href="https://billw.top">billw.top<PageIcon name="external" /></a>
      </span>
    </footer>
  </div>
</template>
