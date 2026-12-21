<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import TurnstileWidget from './TurnstileWidget.vue'
import { clearOwner, identity, loadIdentity, visitorAvatarUrl } from '../lib/identity'
import {
  logoutOwner,
  postComment,
  postGuestbook,
  postOwnerComment,
  resolveApiUrl,
  uuid,
} from '../lib/insights'
import { t } from '../lib/i18n'

const DISPLAY_NAME_KEY = 'billw-display-name'
const EMAIL_RE = /^[^\s@<>"'`,;:()[\]]+@[^\s@<>"'`,;:()[\]]+\.[^\s@<>"'`,;:()[\]]+$/

const props = defineProps({
  language: { type: String, required: true },
  kind: { type: String, default: 'article' },
  articleId: { type: String, default: '' },
  parentId: { type: Number, default: null },
  replyToName: { type: String, default: '' },
  siteKey: { type: String, default: '' },
  legacy: { type: Boolean, default: false },
})
const emit = defineEmits(['submitted', 'cancel'])

const displayName = ref('')
const nickname = ref('')
const email = ref('')
const body = ref('')
const token = ref('')
const submitting = ref(false)
const success = ref(false)
const successLive = ref(false)
const verifyInfo = ref(null)
const errorMessage = ref('')
const widgetKey = ref(0)
const exitingOwner = ref(false)
const notify = reactive({ replies: false, likes: false, moderation: false, account: false })
let clientToken = uuid()

const isReply = computed(() => props.parentId !== null && props.parentId !== undefined)
const ownerMode = computed(() => identity.owner)
const visitor = computed(() => identity.visitor)
const needsIdentity = computed(() => !ownerMode.value && !visitor.value)
const legacyMode = computed(() => props.legacy && !ownerMode.value)
const accountPath = computed(() => (props.language === 'zh' ? '/account/zh' : '/account'))
const placeholder = computed(() => t(props.language, props.kind === 'guestbook' ? 'guestbook.bodyPlaceholder' : 'comments.bodyPlaceholder'))
const submitText = computed(() => {
  if (isReply.value) return t(props.language, 'comments.reply')
  return t(props.language, props.kind === 'guestbook' ? 'guestbook.submit' : 'comments.submit')
})
const submittingText = computed(() => t(props.language, props.kind === 'guestbook' ? 'guestbook.submitting' : 'comments.submitting'))
const emailValid = computed(() => EMAIL_RE.test(email.value.trim()))
const disabled = computed(() => {
  if (submitting.value || !body.value.trim()) return true
  if (ownerMode.value) return false
  if (legacyMode.value) return !nickname.value.trim() || (Boolean(props.siteKey) && !token.value)
  if (needsIdentity.value) return !emailValid.value || !displayName.value.trim()
  return Boolean(props.siteKey) && !token.value
})

onMounted(() => {
  loadIdentity()
  try {
    const saved = localStorage.getItem(DISPLAY_NAME_KEY)
    if (saved) {
      displayName.value = saved
      nickname.value = saved
    }
  } catch {}
})

watch(body, (value) => {
  if (value.trim()) {
    success.value = false
    verifyInfo.value = null
  }
  if (errorMessage.value) errorMessage.value = ''
})

function errorText(error) {
  switch (error?.code) {
    case 'verification_failed': return t(props.language, 'comments.verifyFailed')
    case 'rate_limited': return t(props.language, 'comments.rateLimited')
    case 'duplicate_content': return t(props.language, 'comments.duplicate')
    case 'email_required': return t(props.language, 'comments.emailRequired')
    case 'display_name_required':
    case 'nickname_required': return t(props.language, 'comments.nameRequired')
    case 'invalid_request': return t(props.language, 'comments.invalid')
    case 'writes_unavailable':
    case 'comments_disabled':
    case 'guestbook_disabled':
      return t(props.language, props.kind === 'guestbook' ? 'guestbook.closed' : 'comments.closed')
    case 'owner_required':
      clearOwner()
      return t(props.language, 'comments.genericError')
    default: return t(props.language, 'comments.genericError')
  }
}

async function exitOwnerMode() {
  if (exitingOwner.value) return
  exitingOwner.value = true
  try {
    await logoutOwner()
  } catch {}
  clearOwner()
  exitingOwner.value = false
  await loadIdentity(true)
}

function resetAfterSubmit() {
  body.value = ''
  token.value = ''
  widgetKey.value += 1
  clientToken = uuid()
}

async function submit() {
  if (disabled.value) return
  submitting.value = true
  errorMessage.value = ''
  success.value = false
  verifyInfo.value = null
  try {
    if (ownerMode.value) {
      const payload = {
        scope: props.kind === 'guestbook' ? 'guestbook' : 'article',
        articleId: props.kind === 'guestbook' ? '' : props.articleId,
        language: props.language,
        body: body.value.trim(),
        clientToken,
      }
      if (isReply.value) payload.parentId = props.parentId
      await postOwnerComment(payload)
      success.value = true
      successLive.value = true
      resetAfterSubmit()
      emit('submitted')
      return
    }
    const payload = {
      clientToken,
      body: body.value.trim(),
      language: props.language,
      nickname: legacyMode.value ? nickname.value.trim() : (visitor.value ? visitor.value.displayName : displayName.value.trim()),
      turnstileToken: token.value,
    }
    if (!visitor.value && !legacyMode.value) {
      payload.displayName = displayName.value.trim()
      payload.email = email.value.trim()
      payload.notify = { ...notify }
    }
    if (isReply.value) payload.parentId = props.parentId
    const result = props.kind === 'guestbook'
      ? await postGuestbook(payload)
      : await postComment(props.articleId, payload)
    if (!visitor.value) {
      try {
        localStorage.setItem(DISPLAY_NAME_KEY, legacyMode.value ? nickname.value.trim() : displayName.value.trim())
      } catch {}
    }
    if (result?.verificationRequired) {
      verifyInfo.value = { emailMasked: result.emailMasked || email.value.trim() }
      resetAfterSubmit()
      email.value = ''
      return
    }
    success.value = true
    successLive.value = result?.status === 'published'
    resetAfterSubmit()
    emit('submitted')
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

    <div v-if="ownerMode" class="composer-identity owner-chip">
      <img class="user-avatar" :src="resolveApiUrl(identity.ownerProfile.avatarUrl)" alt="" width="28" height="28" />
      <span class="identity-text">
        <strong>{{ identity.ownerProfile.displayName }}</strong>
        <span class="badge-owner">{{ t(language, 'comments.owner') }}</span>
        <span class="badge-verified" role="img" :title="t(language, 'comments.verifiedTip')" :aria-label="t(language, 'comments.verifiedTip')">
          <svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true">
            <path d="M12 1.8l2.5 2.1 3.2-.4 1.1 3 2.9 1.4-.9 3.1 1.6 2.8-2.4 2.1-.1 3.2-3.2.4-1.9 2.6-2.8-1.1-2.8 1.1-1.9-2.6-3.2-.4-.1-3.2-2.4-2.1L3.2 12l-.9-3.1 2.9-1.4 1.1-3 3.2.4L12 1.8z" fill="#2f6fed" />
            <path d="M8.1 12.2l2.7 2.7 5.1-5.2" fill="none" stroke="#fff" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </span>
        <span class="form-note">{{ t(language, 'comments.postingAsOwner') }}</span>
      </span>
      <button class="text-btn" type="button" :disabled="exitingOwner" @click="exitOwnerMode">{{ t(language, 'comments.exitOwner') }}</button>
    </div>

    <div v-else-if="visitor" class="composer-identity">
      <img class="user-avatar" :src="visitorAvatarUrl(visitor)" alt="" width="28" height="28" />
      <span class="identity-text">
        <strong>{{ visitor.displayName }}</strong>
        <span v-if="visitor.verified" class="badge-verified" role="img" :title="t(language, 'comments.verifiedTip')" :aria-label="t(language, 'comments.verifiedTip')">
          <svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true">
            <path d="M12 1.8l2.5 2.1 3.2-.4 1.1 3 2.9 1.4-.9 3.1 1.6 2.8-2.4 2.1-.1 3.2-3.2.4-1.9 2.6-2.8-1.1-2.8 1.1-1.9-2.6-3.2-.4-.1-3.2-2.4-2.1L3.2 12l-.9-3.1 2.9-1.4 1.1-3 3.2.4L12 1.8z" fill="#2f6fed" />
            <path d="M8.1 12.2l2.7 2.7 5.1-5.2" fill="none" stroke="#fff" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </span>
        <span class="form-note">{{ t(language, 'comments.postingAs', { name: visitor.displayName }) }}</span>
      </span>
      <RouterLink class="text-btn" :to="accountPath">{{ t(language, 'comments.manageIdentity') }}</RouterLink>
    </div>

    <template v-if="legacyMode">
      <div class="composer-fields">
        <input
          v-model="nickname"
          class="text-input"
          type="text"
          maxlength="24"
          autocomplete="nickname"
          :placeholder="t(language, 'comments.displayNamePlaceholder')"
          :aria-label="t(language, 'comments.displayName')"
          required
        />
      </div>
    </template>

    <template v-else-if="needsIdentity">
      <div class="composer-fields">
        <input
          v-model="displayName"
          class="text-input"
          type="text"
          maxlength="24"
          autocomplete="nickname"
          :placeholder="t(language, 'comments.displayNamePlaceholder')"
          :aria-label="t(language, 'comments.displayName')"
          required
        />
        <input
          v-model="email"
          class="text-input"
          type="email"
          maxlength="254"
          autocomplete="email"
          inputmode="email"
          :placeholder="t(language, 'comments.emailPlaceholder')"
          :aria-label="t(language, 'comments.email')"
          required
        />
      </div>
    </template>

    <textarea
      v-model="body"
      class="text-input composer-body"
      rows="3"
      maxlength="2000"
      :placeholder="placeholder"
      :aria-label="placeholder"
      required
    ></textarea>

    <details v-if="needsIdentity && !legacyMode" class="composer-notify">
      <summary>{{ t(language, 'comments.notifyLegend') }}</summary>
      <div class="notify-grid">
        <label class="check-row"><input v-model="notify.replies" type="checkbox" /><span>{{ t(language, 'comments.notifyReplies') }}</span></label>
        <label class="check-row"><input v-model="notify.likes" type="checkbox" /><span>{{ t(language, 'comments.notifyLikes') }}</span></label>
        <label class="check-row"><input v-model="notify.moderation" type="checkbox" /><span>{{ t(language, 'comments.notifyModeration') }}</span></label>
        <label class="check-row"><input v-model="notify.account" type="checkbox" /><span>{{ t(language, 'comments.notifyAccount') }}</span></label>
      </div>
      <p class="form-note">{{ t(language, 'comments.notifyNote') }}</p>
    </details>
    <p v-if="needsIdentity && !legacyMode" class="form-note composer-email-note">{{ t(language, 'comments.emailNote') }}</p>

    <TurnstileWidget v-if="!ownerMode && siteKey" :key="widgetKey" :site-key="siteKey" :language="language" @update:token="token = $event" />

    <div class="composer-actions">
      <button class="submit-button" type="submit" :disabled="disabled">
        {{ submitting ? submittingText : submitText }}
      </button>
      <span v-if="success" class="form-success" role="status">{{ successLive ? t(language, 'comments.submittedLive') : (props.kind === 'guestbook' && !isReply ? t(language, 'guestbook.submitted') : t(language, 'comments.submitted')) }}</span>
      <span v-else-if="errorMessage" class="inline-error" role="alert">{{ errorMessage }}</span>
    </div>

    <div v-if="verifyInfo" class="verify-notice" role="status">
      <strong>{{ t(language, 'comments.verifyRequiredTitle') }}</strong>
      <p>{{ t(language, 'comments.verifyRequired', { email: verifyInfo.emailMasked }) }}</p>
      <p class="form-note">{{ t(language, 'comments.verifyRequiredNote') }}</p>
    </div>
  </form>
</template>
