<script setup>
import { computed, ref, watch } from 'vue'
import TurnstileWidget from './TurnstileWidget.vue'
import { postComment, postGuestbook, uuid } from '../lib/insights'
import { t } from '../lib/i18n'

const props = defineProps({
  language: { type: String, required: true },
  kind: { type: String, default: 'article' },
  articleId: { type: String, default: '' },
  parentId: { type: Number, default: null },
  replyToName: { type: String, default: '' },
  siteKey: { type: String, default: '' },
})
const emit = defineEmits(['submitted', 'cancel'])

const nickname = ref('')
const body = ref('')
const token = ref('')
const submitting = ref(false)
const success = ref(false)
const errorMessage = ref('')
const widgetKey = ref(0)
let clientToken = uuid()

const isReply = computed(() => props.parentId !== null && props.parentId !== undefined)
const placeholder = computed(() => t(props.language, props.kind === 'guestbook' ? 'guestbook.bodyPlaceholder' : 'comments.bodyPlaceholder'))
const submitText = computed(() => {
  if (isReply.value) return t(props.language, 'comments.reply')
  return t(props.language, props.kind === 'guestbook' ? 'guestbook.submit' : 'comments.submit')
})
const submittingText = computed(() => t(props.language, props.kind === 'guestbook' ? 'guestbook.submitting' : 'comments.submitting'))
const successText = computed(() => t(props.language, props.kind === 'guestbook' ? 'guestbook.submitted' : 'comments.submitted'))
const disabled = computed(() => submitting.value || !body.value.trim() || (Boolean(props.siteKey) && !token.value))

function errorText(error) {
  switch (error?.code) {
    case 'verification_failed': return t(props.language, 'comments.verifyFailed')
    case 'rate_limited': return t(props.language, 'comments.rateLimited')
    case 'duplicate_content': return t(props.language, 'comments.duplicate')
    case 'invalid_request': return t(props.language, 'comments.invalid')
    case 'writes_unavailable':
    case 'comments_disabled':
    case 'guestbook_disabled':
      return t(props.language, props.kind === 'guestbook' ? 'guestbook.closed' : 'comments.closed')
    default: return t(props.language, 'comments.genericError')
  }
}

watch(body, (value) => {
  // Typing a new message clears the previous confirmation; clearing the field
  // programmatically after a successful submit leaves it visible.
  if (value.trim()) success.value = false
  if (errorMessage.value) errorMessage.value = ''
})

async function submit() {
  if (disabled.value) return
  submitting.value = true
  errorMessage.value = ''
  success.value = false
  const payload = {
    clientToken,
    nickname: nickname.value.trim(),
    body: body.value.trim(),
    language: props.language,
    turnstileToken: token.value,
  }
  if (isReply.value) payload.parentId = props.parentId
  try {
    if (props.kind === 'guestbook') await postGuestbook(payload)
    else await postComment(props.articleId, payload)
    success.value = true
    body.value = ''
    token.value = ''
    widgetKey.value += 1
    clientToken = uuid()
    if (isReply.value) emit('submitted')
  } catch (error) {
    errorMessage.value = errorText(error)
    if (error?.code === 'verification_failed') {
      token.value = ''
      widgetKey.value += 1
    }
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <form class="composer" @submit.prevent="submit">
    <p v-if="isReply" class="composer-reply-to">
      <span>{{ t(language, 'comments.replyingTo', { name: replyToName || t(language, 'comments.anonymous') }) }}</span>
      <button class="text-btn" type="button" @click="$emit('cancel')">{{ t(language, 'comments.cancel') }}</button>
    </p>
    <input
      v-if="!isReply"
      v-model="nickname"
      class="text-input"
      type="text"
      maxlength="24"
      autocomplete="nickname"
      :placeholder="t(language, 'comments.nicknamePlaceholder')"
      :aria-label="t(language, 'comments.nickname')"
    />
    <textarea
      v-model="body"
      class="text-input composer-body"
      rows="3"
      maxlength="2000"
      :placeholder="placeholder"
      :aria-label="placeholder"
      required
    ></textarea>
    <TurnstileWidget v-if="siteKey" :key="widgetKey" :site-key="siteKey" :language="language" @update:token="token = $event" />
    <div class="composer-actions">
      <button class="submit-button" type="submit" :disabled="disabled">
        {{ submitting ? submittingText : submitText }}
      </button>
      <span v-if="success" class="form-success" role="status">{{ successText }}</span>
      <span v-else-if="errorMessage" class="inline-error" role="alert">{{ errorMessage }}</span>
    </div>
  </form>
</template>
