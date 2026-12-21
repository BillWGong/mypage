<script setup>
import { ref } from 'vue'
import { identity } from '../lib/identity'
import { setCommentLike } from '../lib/insights'
import { t } from '../lib/i18n'

const props = defineProps({
  comment: { type: Object, required: true },
  language: { type: String, default: 'en' },
})

const busy = ref(false)
const hint = ref('')
let hintTimer = null

function showHint(key) {
  hint.value = t(props.language, key)
  if (hintTimer) clearTimeout(hintTimer)
  hintTimer = setTimeout(() => { hint.value = '' }, 6000)
}

async function toggle() {
  if (busy.value) return
  if (!identity.visitor) {
    showHint('comments.likeAuth')
    return
  }
  if (!identity.visitor.emailVerified) {
    showHint('comments.likeAuth')
    return
  }
  busy.value = true
  const nextAction = props.comment.likedByMe ? 'unlike' : 'like'
  try {
    const data = await setCommentLike(props.comment.id, nextAction)
    props.comment.likedByMe = Boolean(data.liked)
    props.comment.likeCount = Number(data.likes) || 0
  } catch (error) {
    if (error?.status === 401 || error?.code === 'login_required') showHint('comments.likeAuth')
    else if (error?.code === 'self_like') showHint('comments.likeSelf') 
    else showHint('comments.likeError')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <span class="like-wrap">
    <button
      class="text-btn like-btn"
      :class="{ liked: comment.likedByMe }"
      type="button"
      :disabled="busy"
      :aria-pressed="comment.likedByMe ? 'true' : 'false'"
      :aria-label="t(language, 'comments.likeAria')"
      @click="toggle"
    >
      <svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true" focusable="false">
        <path d="M7 10.5v9H4.2a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1H7zm0 0l3.6-7a1.6 1.6 0 0 1 3 .8v4.2h4.9a2 2 0 0 1 2 2.4l-1.3 6.5a2 2 0 0 1-2 1.6H7" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
      <span>{{ comment.likedByMe ? t(language, 'comments.liked') : t(language, 'comments.like') }}</span>
      <span v-if="comment.likeCount > 0" class="like-count">{{ comment.likeCount }}</span>
    </button>
    <span v-if="hint" class="form-note like-hint" role="status">{{ hint }}</span>
  </span>
</template>
