<script setup>
import { computed, onMounted, ref, watchEffect } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { clearOwner, identity, loadIdentity, setOwner } from '../lib/identity'
import { exchangeOwnerCode, logoutOwner } from '../lib/insights'
import { applyHead, ownerHead } from '../lib/head'
import { formatCommentTime, t } from '../lib/i18n'

const props = defineProps({
  language: { type: String, default: 'en' },
})
const route = useRoute()
const router = useRouter()

watchEffect(() => applyHead(ownerHead()))

const state = ref('loading') // loading | active | not_active | error | exiting
const ownerInfo = ref(null)

const guestbookPath = computed(() => (props.language === 'zh' ? '/guestbook/zh' : '/guestbook'))

async function activate() {
  const code = typeof route.query.code === 'string' ? route.query.code : ''
  state.value = 'loading'
  await loadIdentity(true)
  if (code) {
    try {
      const data = await exchangeOwnerCode(code)
      setOwner(true, data.owner, data.expiresAt)
      ownerInfo.value = { profile: data.owner, expiresAt: data.expiresAt }
      state.value = 'active'
      // Remove the one-time code from the address bar and history entry.
      try {
        window.history.replaceState({}, '', route.path)
      } catch {}
    } catch {
      state.value = 'error'
    }
    return
  }
  if (identity.owner) {
    ownerInfo.value = { profile: identity.ownerProfile, expiresAt: identity.ownerExpiresAt }
    state.value = 'active'
  } else {
    state.value = 'not_active'
  }
}

async function exitOwner() {
  if (state.value === 'exiting') return
  state.value = 'exiting'
  try {
    await logoutOwner()
  } catch {}
  clearOwner()
  ownerInfo.value = null
  state.value = 'not_active'
}

onMounted(activate)
</script>

<template>
  <div class="account-page owner-page">
    <header class="essays-head">
      <p class="eyebrow">{{ t(language, 'owner.eyebrow') }}</p>
      <h1>{{ t(language, 'owner.title') }}</h1>
    </header>

    <section class="identity-card" aria-live="polite">
      <template v-if="state === 'loading'">
        <p class="form-note">{{ t(language, 'owner.activating') }}</p>
      </template>

      <template v-else-if="state === 'error'">
        <h2>{{ t(language, 'owner.notActiveTitle') }}</h2>
        <p>{{ t(language, 'owner.error') }}</p>
        <div class="identity-actions">
          <a class="text-btn strong" href="https://insights.billw.top/">BillW Insights</a>
          <RouterLink class="text-btn" to="/">{{ t(language, 'owner.openHome') }}</RouterLink>
        </div>
      </template>

      <template v-else-if="state === 'active' || state === 'exiting'">
        <div class="owner-card-head">
          <img class="user-avatar" :src="ownerInfo?.profile?.avatarUrl ? (ownerInfo.profile.avatarUrl.startsWith('http') ? ownerInfo.profile.avatarUrl : 'https://api.billw.top' + ownerInfo.profile.avatarUrl) : 'https://api.billw.top/v1/avatars/owner'" alt="" width="44" height="44" />
          <div>
            <h2>{{ t(language, 'owner.currentTitle') }}</h2>
            <p class="owner-card-name">
              <strong>{{ ownerInfo?.profile?.displayName || 'BillW Gong' }}</strong>
              <span class="badge-owner">{{ t(language, 'comments.owner') }}</span>
            </p>
          </div>
        </div>
        <p>{{ t(language, 'owner.activatedBody') }}</p>
        <p v-if="ownerInfo?.expiresAt" class="form-note">{{ t(language, 'owner.expires', { time: formatCommentTime(ownerInfo.expiresAt, language) }) }}</p>
        <div class="identity-actions">
          <RouterLink class="submit-button link-button" :to="guestbookPath">{{ t(language, 'owner.openGuestbook') }}</RouterLink>
          <RouterLink class="text-btn strong" to="/">{{ t(language, 'owner.openHome') }}</RouterLink>
          <button class="text-btn" type="button" :disabled="state === 'exiting'" @click="exitOwner">{{ state === 'exiting' ? t(language, 'owner.exiting') : t(language, 'owner.exit') }}</button>
        </div>
      </template>

      <template v-else>
        <h2>{{ t(language, 'owner.notActiveTitle') }}</h2>
        <p>{{ t(language, 'owner.notActiveBody') }}</p>
        <div class="identity-actions">
          <a class="submit-button link-button" href="https://insights.billw.top/settings">BillW Insights · Settings</a>
          <RouterLink class="text-btn" to="/">{{ t(language, 'owner.openHome') }}</RouterLink>
        </div>
      </template>
    </section>
  </div>
</template>
