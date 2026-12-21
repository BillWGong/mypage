<script setup>
import { onMounted, ref, watch } from 'vue'
import { fetchLikeState, getArticleStats, setLike } from '../lib/insights'
import { formatCount, t } from '../lib/i18n'

const props = defineProps({
  articleId: { type: String, required: true },
  language: { type: String, required: true },
})

const ready = ref(false)
const liked = ref(false)
const count = ref(0)
const busy = ref(false)
const error = ref(false)

async function load() {
  if (typeof window === 'undefined') return
  ready.value = false
  error.value = false
  try {
    const [likeState, stats] = await Promise.all([fetchLikeState(props.articleId), getArticleStats(props.articleId)])
    liked.value = likeState
    count.value = Number(stats?.likes) || 0
    ready.value = true
  } catch {
    ready.value = false
  }
}

async function toggle() {
  if (!ready.value || busy.value) return
  busy.value = true
  error.value = false
  // Send the explicit target state, never a blind toggle.
  const action = liked.value ? 'unlike' : 'like'
  try {
    const result = await setLike(props.articleId, action)
    liked.value = result.liked
    count.value = result.likes
  } catch {
    error.value = true
  } finally {
    busy.value = false
  }
}

onMounted(load)
watch(() => props.articleId, load)
</script>

<template>
  <div v-if="ready" class="like-row">
    <button
      class="like-button"
      :class="{ 'is-liked': liked }"
      type="button"
      :aria-pressed="liked ? 'true' : 'false'"
      :aria-label="t(language, 'like.aria')"
      :disabled="busy"
      @click="toggle"
    >
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M12 20.3 4.7 13a4.7 4.7 0 0 1 6.6-6.7l.7.7.7-.7a4.7 4.7 0 0 1 6.6 6.7Z" />
      </svg>
      <span>{{ liked ? t(language, 'like.liked') : t(language, 'like.button') }}</span>
      <span class="like-count">{{ formatCount(count, language) }}</span>
    </button>
    <span v-if="error" class="inline-error" role="alert">{{ t(language, 'like.error') }}</span>
  </div>
</template>
