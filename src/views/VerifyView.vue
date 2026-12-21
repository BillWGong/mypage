<script setup>
import { computed, onMounted, ref, watchEffect } from 'vue'
import { useRoute } from 'vue-router'
import { avatarUrl, identity, setVisitor } from '../lib/identity'
import { confirmVerify, fetchVerifyPreview } from '../lib/insights'
import { applyHead, verifyHead } from '../lib/head'
import { t } from '../lib/i18n'

const props = defineProps({
  language: { type: String, default: 'en' },
})
const route = useRoute()

watchEffect(() => applyHead(verifyHead(props.language)))

const state = ref('loading') // loading | ready | invalid | error | confirming | done
const preview = ref(null)
const result = ref(null)
const errorKind = ref('')

const token = computed(() => {
  const raw = route.query.token
  return typeof raw === 'string' ? raw : ''
})
const guestbookPath = computed(() => (props.language === 'zh' ? '/guestbook/zh' : '/guestbook'))
const accountPath = computed(() => (props.language === 'zh' ? '/account/zh' : '/account'))

async function load() {
  if (!token.value) {
    state.value = 'invalid'
    return
  }
  state.value = 'loading'
  try {
    preview.value = await fetchVerifyPreview(token.value)
    state.value = 'ready'
  } catch (error) {
    if (error?.code === 'invalid_token' || error?.code === 'visitor_disabled') state.value = 'invalid'
    else state.value = 'error'
  }
}

async function confirm() {
  if (state.value === 'confirming') return
  state.value = 'confirming'
  errorKind.value = ''
  try {
    const data = await confirmVerify(token.value)
    result.value = data
    setVisitor(data.visitor)
    identity.loaded = true
    state.value = 'done'
  } catch (error) {
    errorKind.value = error?.code || 'generic'
    state.value = 'error'
  }
}

function retry() {
  if (preview.value) confirm()
  else load()
}

onMounted(load)
</script>

<template>
  <div class="account-page verify-page">
    <header class="essays-head">
      <p class="eyebrow">{{ t(language, 'verify.eyebrow') }}</p>
      <h1>{{ t(language, 'verify.title') }}</h1>
    </header>

    <section class="identity-card" aria-live="polite">
      <template v-if="state === 'loading' || state === 'confirming'">
        <p class="form-note">{{ state === 'confirming' ? t(language, 'verify.confirming') : t(language, 'verify.loading') }}</p>
      </template>

      <template v-else-if="state === 'invalid'">
        <h2>{{ t(language, 'verify.invalidTitle') }}</h2>
        <p>{{ t(language, 'verify.invalidBody') }}</p>
        <p class="identity-links">
          <RouterLink :to="accountPath">{{ t(language, 'verify.goAccount') }}</RouterLink>
          <RouterLink to="/">{{ t(language, 'verify.backHome') }}</RouterLink>
        </p>
      </template>

      <template v-else-if="state === 'error'">
        <h2>{{ t(language, 'verify.invalidTitle') }}</h2>
        <p>{{ t(language, 'verify.invalidBody') }}</p>
        <p class="identity-links">
          <button class="text-btn strong" type="button" @click="retry">{{ t(language, 'comments.retry') }}</button>
          <RouterLink :to="accountPath">{{ t(language, 'verify.goAccount') }}</RouterLink>
        </p>
      </template>

      <template v-else-if="state === 'ready' && preview">
        <h2>{{ t(language, 'verify.confirmTitle') }}</h2>
        <p>{{ t(language, 'verify.confirmIntro', { email: preview.email, name: preview.displayName }) }}</p>
        <div v-if="preview.pendingComment" class="verify-pending">
          <p class="verify-pending-label">{{ t(language, 'verify.pendingLabel') }}</p>
          <blockquote class="verify-quote">{{ preview.pendingComment.bodyPreview }}</blockquote>
          <p class="form-note">{{ t(language, 'verify.pendingNote') }}</p>
        </div>
        <div class="identity-actions">
          <button class="submit-button" type="button" :disabled="state === 'confirming'" @click="confirm">{{ t(language, 'verify.confirmButton') }}</button>
        </div>
      </template>

      <template v-else-if="state === 'done' && result">
        <h2>{{ t(language, 'verify.doneTitle') }}</h2>
        <p>{{ t(language, 'verify.doneBody', { name: result.visitor?.displayName || preview?.displayName || '' }) }}</p>
        <p v-if="result.pendingComment">{{ t(language, 'verify.donePending') }}</p>
        <div class="identity-actions">
          <RouterLink v-if="result.pendingComment?.scope === 'guestbook'" class="submit-button link-button" :to="guestbookPath">{{ t(language, 'verify.viewGuestbook') }}</RouterLink>
          <RouterLink class="text-btn strong" :to="accountPath">{{ t(language, 'verify.goAccount') }}</RouterLink>
          <RouterLink class="text-btn" to="/">{{ t(language, 'verify.backHome') }}</RouterLink>
        </div>
      </template>
    </section>
  </div>
</template>
