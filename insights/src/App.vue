<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { auth, logout } from './api'
import { locale, setLocale, t } from './i18n'
import { applyTheme, readTheme, saveTheme } from './theme'

const route = useRoute()
const router = useRouter()
const theme = ref(readTheme())
const themes = ['system', 'light', 'dark']

const themeLabel = computed(() => {
  const labels = locale.value === 'zh'
    ? { system: '跟随系统', light: '浅色', dark: '深色' }
    : { system: 'System', light: 'Light', dark: 'Dark' }
  return labels[theme.value]
})

function cycleTheme() {
  const next = themes[(themes.indexOf(theme.value) + 1) % themes.length]
  theme.value = next
  saveTheme(next)
}

function toggleLocale() {
  setLocale(locale.value === 'zh' ? 'en' : 'zh')
}

async function signOut() {
  await logout()
  router.replace({ name: 'login' })
}

let media
function onSystemThemeChange() {
  if (theme.value === 'system') applyTheme('system')
}
onMounted(() => {
  media = window.matchMedia?.('(prefers-color-scheme: dark)')
  media?.addEventListener?.('change', onSystemThemeChange)
})
onUnmounted(() => media?.removeEventListener?.('change', onSystemThemeChange))

const nav = computed(() => [
  { name: 'overview', to: '/', label: t('nav.overview') },
  { name: 'analytics', to: '/analytics', label: t('nav.analytics') },
])
const notReady = computed(() => (locale.value === 'zh' ? '（未启用）' : ' (not enabled)'))
const identityNav = computed(() => [
  { name: 'visitors', to: '/visitors', label: t('nav.visitors') + notReady.value },
  { name: 'verifications', to: '/verification', label: t('nav.verification') + notReady.value },
])
const engagementNav = computed(() => [
  { name: 'likes', to: '/engagement/likes', label: t('nav.likes') },
  { name: 'comment-likes', to: '/engagement/comment-likes', label: t('nav.commentLikes') + notReady.value },
  { name: 'comments', to: '/engagement/comments', label: t('nav.comments') },
  { name: 'guestbook', to: '/engagement/guestbook', label: t('nav.guestbook') },
  { name: 'moderation', to: '/engagement/moderation', label: t('nav.moderation') },
  { name: 'reports', to: '/engagement/reports', label: t('nav.reports') },
])
const emailNav = computed(() => [
  { name: 'email', to: '/email', label: t('nav.email') + notReady.value },
  { name: 'templates', to: '/email/templates', label: t('nav.templates') + notReady.value },
  { name: 'compose', to: '/email/compose', label: t('nav.compose') + notReady.value },
])
</script>

<template>
  <RouterView v-if="route.meta.public" />
  <div v-else class="layout">
    <aside class="sidebar">
      <RouterLink class="brand" to="/">
        <span class="brand-mark">bw</span>
        <span>BillW <em>Insights</em></span>
      </RouterLink>
      <nav class="nav" aria-label="Primary">
        <RouterLink v-for="item in nav" :key="item.name" class="nav-link" :to="item.to" :class="{ active: route.name === item.name }">
          {{ item.label }}
        </RouterLink>

        <p class="nav-heading">{{ t('nav.visitors') }}</p>
        <RouterLink
          v-for="item in identityNav"
          :key="item.name"
          class="nav-link nav-sub"
          :to="item.to"
          :class="{ active: route.name === item.name }"
        >
          {{ item.label }}
        </RouterLink>

        <p class="nav-heading">{{ t('nav.engagement') }}</p>
        <RouterLink
          v-for="item in engagementNav"
          :key="item.name"
          class="nav-link nav-sub"
          :to="item.to"
          :class="{ active: route.name === item.name }"
        >
          {{ item.label }}
        </RouterLink>

        <p class="nav-heading">{{ t('nav.email') }}</p>
        <RouterLink
          v-for="item in emailNav"
          :key="item.name"
          class="nav-link nav-sub"
          :to="item.to"
          :class="{ active: route.name === item.name }"
        >
          {{ item.label }}
        </RouterLink>

        <p class="nav-heading">&nbsp;</p>
        <RouterLink class="nav-link" to="/mail" :class="{ active: route.name === 'mail' }">{{ t('nav.mail') }}{{ notReady }}</RouterLink>
        <RouterLink class="nav-link" to="/settings" :class="{ active: route.name === 'settings' }">{{ t('nav.settings') }}</RouterLink>
        <RouterLink class="nav-link" to="/system" :class="{ active: route.name === 'system' }">{{ t('nav.system') }}</RouterLink>
      </nav>
    </aside>
    <div class="main">
      <header class="topbar">
        <span class="topbar-brand">{{ t('brand') }}</span>
        <div class="topbar-actions">
          <button class="btn btn-ghost btn-small" type="button" @click="toggleLocale">{{ locale === 'zh' ? 'EN' : '中文' }}</button>
          <button class="btn btn-ghost btn-small" type="button" :title="t('theme')" @click="cycleTheme">{{ themeLabel }}</button>
          <span class="topbar-user">{{ auth.user?.username || 'admin' }}</span>
          <button class="btn btn-ghost btn-small" type="button" @click="signOut">{{ t('auth.logout') }}</button>
        </div>
      </header>
      <main class="content">
        <RouterView />
      </main>
    </div>
  </div>
</template>
