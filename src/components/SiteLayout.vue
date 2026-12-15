<script setup>
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import Cover from './Cover.vue'
import PageIcon from './PageIcon.vue'
import ThemeSwitcher from './ThemeSwitcher.vue'

const route = useRoute()
const inEssays = computed(() => route.path === '/essays' || route.path.startsWith('/essays/'))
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
        </nav>
        <ThemeSwitcher />
      </div>
    </header>

    <main id="main" tabindex="-1">
      <slot />
    </main>

    <footer class="site-footer">
      <span>© {{ new Date().getFullYear() }} BillW Gong</span>
      <span class="build-credit" lang="en">Proudly built with Vue 3 and Vite.</span>
      <a href="https://billw.top">billw.top<PageIcon name="external" /></a>
    </footer>
  </div>
</template>
