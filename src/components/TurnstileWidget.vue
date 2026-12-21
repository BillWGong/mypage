<script setup>
import { onMounted, onUnmounted, ref } from 'vue'
import { t } from '../lib/i18n'

const props = defineProps({
  siteKey: { type: String, required: true },
  language: { type: String, default: 'en' },
})
const emit = defineEmits(['update:token'])

const container = ref(null)
const state = ref('loading')
let widgetId = null

let scriptPromise = null
function loadTurnstile() {
  if (typeof window === 'undefined') return Promise.reject(new Error('no window'))
  if (window.turnstile) return Promise.resolve(window.turnstile)
  if (!scriptPromise) {
    scriptPromise = new Promise((resolve, reject) => {
      const script = document.createElement('script')
      script.src = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
      script.async = true
      script.defer = true
      script.dataset.turnstile = ''
      script.onload = () => (window.turnstile ? resolve(window.turnstile) : reject(new Error('missing turnstile')))
      script.onerror = () => reject(new Error('failed to load turnstile'))
      document.head.appendChild(script)
    })
  }
  return scriptPromise
}

onMounted(async () => {
  try {
    const turnstile = await loadTurnstile()
    if (!container.value) return
    widgetId = turnstile.render(container.value, {
      sitekey: props.siteKey,
      theme: 'auto',
      callback: (token) => {
        state.value = 'ready'
        emit('update:token', token)
      },
      'expired-callback': () => emit('update:token', ''),
      'error-callback': () => {
        state.value = 'error'
        emit('update:token', '')
      },
    })
    state.value = 'ready'
  } catch {
    state.value = 'error'
    emit('update:token', '')
  }
})

onUnmounted(() => {
  try {
    if (widgetId !== null && window.turnstile?.remove) window.turnstile.remove(widgetId)
  } catch {}
  widgetId = null
})
</script>

<template>
  <div class="turnstile-wrap">
    <div ref="container" class="turnstile-host"></div>
    <p v-if="state === 'loading'" class="form-note">{{ t(language, 'comments.verifyLoading') }}</p>
    <p v-else-if="state === 'error'" class="inline-error" role="alert">{{ t(language, 'comments.verifyUnavailable') }}</p>
  </div>
</template>
