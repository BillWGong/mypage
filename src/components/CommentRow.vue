<script setup>
import { computed, ref, watch } from 'vue'
import CommentLikeButton from './CommentLikeButton.vue'
import UserAvatar from './UserAvatar.vue'
import VerifiedBadge from './VerifiedBadge.vue'
import { identity } from '../lib/identity'
import { deleteOwnerComment, editOwnerComment, pinOwnerComment } from '../lib/insights'
import { formatCommentTime, t } from '../lib/i18n'

const props = defineProps({
  item: { type: Object, required: true },
  language: { type: String, default: 'en' },
  rootId: { type: Number, default: 0 },
  depth: { type: String, default: 'root' },
  canReply: { type: Boolean, default: false },
  canPin: { type: Boolean, default: false },
  showLikes: { type: Boolean, default: true },
  canReport: { type: Boolean, default: false },
  reported: { type: Boolean, default: false },
  reportBusy: { type: Boolean, default: false },
  reportError: { type: Boolean, default: false },
})
const emit = defineEmits(['reply', 'report', 'changed'])

const editing = ref(false)
const editBody = ref('')
const busy = ref(false)
const actionError = ref('')

const ownerMode = computed(() => identity.owner)
const canManageOwn = computed(() => ownerMode.value && props.item.owner)
const canPinItem = computed(() => ownerMode.value && props.canPin)

function nameOf(item) {
  return item.nickname || t(props.language, 'comments.anonymous')
}

function startEdit() {
  editing.value = true
  editBody.value = props.item.body || ''
  actionError.value = ''
}

async function saveEdit() {
  if (busy.value || !editBody.value.trim()) return
  busy.value = true
  actionError.value = ''
  try {
    await editOwnerComment(props.item.id, editBody.value.trim())
    editing.value = false
    emit('changed')
  } catch {
    actionError.value = t(props.language, 'comments.genericError')
  } finally {
    busy.value = false
  }
}

async function remove() {
  if (busy.value) return
  if (!window.confirm(t(props.language, 'comments.confirmDelete'))) return
  busy.value = true
  actionError.value = ''
  try {
    await deleteOwnerComment(props.item.id)
    emit('changed')
  } catch {
    actionError.value = t(props.language, 'comments.genericError')
  } finally {
    busy.value = false
  }
}

async function togglePin() {
  if (busy.value) return
  busy.value = true
  actionError.value = ''
  try {
    await pinOwnerComment(props.item.id, !props.item.pinned)
    emit('changed')
  } catch {
    actionError.value = t(props.language, 'comments.genericError')
  } finally {
    busy.value = false
  }
}

watch(() => props.item.id, () => {
  editing.value = false
  actionError.value = ''
})
</script>

<template>
  <div class="comment-row" :class="{ 'is-owner': item.owner, 'is-verified': item.verified }">
    <UserAvatar :item="item" :size="depth === 'reply' ? 28 : 34" />
    <div class="comment-main">
      <div class="comment-meta">
        <strong class="comment-name">{{ nameOf(item) }}</strong>
        <VerifiedBadge :item="item" :language="language" />
        <span v-if="item.pinned" class="badge-pinned">
          <svg viewBox="0 0 24 24" width="12" height="12" aria-hidden="true" focusable="false">
            <path d="M9 3h6l-1 6 3.5 2.8v1.7H13v6.2l-1 1.3-1-1.3v-6.2H6.5v-1.7L10 9 9 3z" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" />
          </svg>
          {{ t(language, 'comments.pinned') }}
        </span>
        <span v-if="depth === 'reply' && item.replyToId && item.replyToId !== rootId" class="comment-reply-to">
          {{ t(language, 'comments.replyingTo', { name: item.replyToName || t(language, 'comments.anonymous') }) }}
        </span>
        <time class="comment-time" :datetime="new Date(item.createdAt * 1000).toISOString()">{{ formatCommentTime(item.createdAt, language) }}</time>
        <span v-if="item.editedAt" class="comment-edited">{{ t(language, 'comments.edited') }}</span>
      </div>

      <form v-if="editing" class="comment-edit" @submit.prevent="saveEdit">
        <textarea v-model="editBody" class="text-input composer-body" rows="3" maxlength="2000" :aria-label="t(language, 'comments.edit')"></textarea>
        <div class="composer-actions">
          <button class="submit-button" type="submit" :disabled="busy || !editBody.trim()">{{ busy ? t(language, 'comments.submitting') : t(language, 'comments.save') }}</button>
          <button class="text-btn" type="button" @click="editing = false">{{ t(language, 'comments.cancel') }}</button>
        </div>
      </form>
      <div v-else class="comment-body" v-html="item.bodyHtml"></div>

      <div class="comment-actions">
        <CommentLikeButton v-if="showLikes" :comment="item" :language="language" />
        <button v-if="canReply" class="text-btn" type="button" @click="emit('reply')">{{ t(language, 'comments.reply') }}</button>
        <template v-if="canManageOwn && !editing">
          <button class="text-btn" type="button" :disabled="busy" @click="startEdit">{{ t(language, 'comments.edit') }}</button>
          <button class="text-btn" type="button" :disabled="busy" @click="remove">{{ t(language, 'comments.delete') }}</button>
        </template>
        <button v-if="canPinItem" class="text-btn" type="button" :disabled="busy" @click="togglePin">
          {{ item.pinned ? t(language, 'comments.unpin') : t(language, 'comments.pin') }}
        </button>
        <button
          v-if="canReport && !reported"
          class="text-btn"
          type="button"
          :disabled="reportBusy"
          @click="emit('report')"
        >{{ t(language, 'comments.report') }}</button>
        <span v-if="reported" class="form-note">{{ t(language, 'comments.reported') }}</span>
        <span v-if="reportError" class="inline-error" role="alert">{{ t(language, 'comments.reportError') }}</span>
        <span v-if="actionError" class="inline-error" role="alert">{{ actionError }}</span>
      </div>
    </div>
  </div>
</template>
