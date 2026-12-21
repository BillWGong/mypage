<script setup>
import { onMounted, ref, watch } from 'vue'
import { api } from '../api'
import { t } from '../i18n'
import { formatDateTime } from '../format'

const props = defineProps({
  scope: { type: String, default: '' },
  initialStatus: { type: String, default: '' },
  titleKey: { type: String, required: true },
  showNote: { type: Boolean, default: false },
})

const status = ref(props.initialStatus)
const query = ref('')
const items = ref([])
const nextCursor = ref(null)
const hasMore = ref(false)
const loading = ref(true)
const loadingMore = ref(false)
const error = ref(false)
const actionError = ref('')
const busyId = ref(null)
const replyFor = ref(null)
const replyBody = ref('')
const replyBusy = ref(false)
const editFor = ref(null)
const editBody = ref('')
const editBusy = ref(false)

const statuses = ['', 'pending', 'published', 'rejected', 'deleted']

function statusLabel(value) {
  return value ? t(`status.${value}`) : t('common.all')
}

function roleLabel(role) {
  return { owner: 'comments.roleOwner', visitor: 'comments.roleVisitor', legacy: 'comments.roleLegacy' }[role] || role || ''
}

async function load(reset = true) {
  if (reset) {
    loading.value = true
    error.value = false
  } else {
    loadingMore.value = true
  }
  actionError.value = ''
  try {
    const params = new URLSearchParams()
    if (props.scope) params.set('scope', props.scope)
    if (status.value) params.set('status', status.value)
    if (query.value.trim()) params.set('q', query.value.trim())
    params.set('limit', '30')
    if (!reset && nextCursor.value) params.set('cursor', String(nextCursor.value))
    const page = await api(`/api/comments?${params.toString()}`)
    items.value = reset ? page.items : [...items.value, ...page.items]
    nextCursor.value = page.nextCursor
    hasMore.value = page.hasMore
  } catch {
    if (reset) error.value = true
    else actionError.value = t('common.error')
  } finally {
    loading.value = false
    loadingMore.value = false
  }
}

async function act(item, action) {
  if (action === 'delete' && !window.confirm(`${t('comments.delete')} #${item.id}?`)) return
  busyId.value = item.id
  actionError.value = ''
  try {
    await api(`/api/comments/${item.id}/${action}`, { method: 'POST' })
    await load(true)
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    busyId.value = null
  }
}

async function togglePin(item) {
  busyId.value = item.id
  actionError.value = ''
  try {
    await api(`/api/comments/${item.id}/pin`, { method: 'POST', body: { pinned: !item.pinned } })
    await load(true)
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    busyId.value = null
  }
}

function openReply(item) {
  replyFor.value = replyFor.value === item.id ? null : item.id
  replyBody.value = ''
  actionError.value = ''
}

async function sendReply(item) {
  if (!replyBody.value.trim() || replyBusy.value) return
  replyBusy.value = true
  actionError.value = ''
  try {
    await api(`/api/comments/${item.id}/reply`, { method: 'POST', body: { body: replyBody.value } })
    replyFor.value = null
    replyBody.value = ''
    await load(true)
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    replyBusy.value = false
  }
}

function openEdit(item) {
  editFor.value = editFor.value === item.id ? null : item.id
  editBody.value = item.body || ''
  actionError.value = ''
}

async function saveEdit(item) {
  if (!editBody.value.trim() || editBusy.value) return
  editBusy.value = true
  actionError.value = ''
  try {
    await api(`/api/comments/${item.id}`, { method: 'PATCH', body: { body: editBody.value } })
    editFor.value = null
    editBody.value = ''
    await load(true)
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    editBusy.value = false
  }
}

watch(status, () => load(true))
onMounted(() => load(true))
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">Engagement</p>
        <h1>{{ t(titleKey) }}</h1>
      </div>
      <button class="btn" type="button" @click="load(true)">{{ t('common.refresh') }}</button>
    </div>

    <p v-if="showNote" class="note">{{ t('comments.pendingNote') }}</p>

    <div class="filters">
      <label class="field field-inline">
        <span>{{ t('comments.status') }}</span>
        <select v-model="status" class="input">
          <option v-for="item in statuses" :key="item" :value="item">{{ statusLabel(item) }}</option>
        </select>
      </label>
      <form class="search-form" @submit.prevent="load(true)">
        <input v-model="query" class="input" type="search" :placeholder="t('comments.searchPlaceholder')" />
        <button class="btn" type="submit">{{ t('common.search') }}</button>
      </form>
    </div>
    <p v-if="actionError" class="form-error" role="alert">{{ actionError }}</p>

    <p v-if="loading" class="state-box">{{ t('common.loading') }}</p>
    <div v-else-if="error" class="state-box">
      <p>{{ t('common.error') }}</p>
      <button class="btn" type="button" @click="load(true)">{{ t('common.retry') }}</button>
    </div>
    <p v-else-if="!items.length" class="state-box">{{ t('comments.empty') }}</p>
    <template v-else>
      <ul class="moderation-list">
        <li v-for="item in items" :key="item.id" class="moderation-item">
          <div class="moderation-meta">
            <img v-if="item.avatarUrl" class="admin-avatar" :src="item.avatarUrl" alt="" width="24" height="24" loading="lazy" />
            <strong>{{ item.nickname || t('common.anonymous') }}</strong>
            <span v-if="item.role === 'owner'" class="badge badge-admin">{{ t('comments.roleOwner') }}</span>
            <span v-else class="badge badge-plain">{{ t(roleLabel(item.role)) }}</span>
            <span v-if="item.visitorVerified" class="badge badge-verified">{{ t('comments.verifiedBadge') }}</span>
            <span v-if="item.visitorEmail" class="muted small">{{ item.visitorEmail }}</span>
            <span v-if="item.visitorId && item.emailVerified" class="badge badge-published">{{ t('comments.emailVerified') }}</span>
            <span v-if="item.visitorId && !item.emailVerified" class="badge badge-pending">{{ t('visitors.emailPending') }}</span>
            <span class="badge" :class="`badge-${item.status}`">{{ t(`status.${item.status}`) }}</span>
            <span class="badge badge-plain">{{ t(`scope.${item.scope}`) }}</span>
            <span v-if="item.pinned" class="badge badge-verified">{{ t('comments.pinnedBadge') }}</span>
            <span v-if="item.parentId" class="badge badge-plain">#{{ item.id }} → #{{ item.parentId }}</span>
            <span v-if="item.likeCount" class="badge badge-plain">♥ {{ item.likeCount }}</span>
            <span v-if="item.reportCount" class="badge badge-danger">{{ t('comments.reports', { n: item.reportCount }) }}</span>
            <span class="muted small">#{{ item.id }} · {{ formatDateTime(item.createdAt) }}</span>
          </div>
          <p v-if="item.scope === 'article'" class="moderation-article muted small">
            {{ item.articleTitle || item.articleId }} · {{ item.language === 'zh' ? '中文' : 'EN' }}
          </p>
          <div class="comment-body" v-html="item.bodyHtml"></div>
          <div class="moderation-actions">
            <button v-if="item.status === 'pending' || item.status === 'rejected'" class="btn btn-small btn-primary" type="button" :disabled="busyId === item.id" @click="act(item, 'approve')">{{ t('comments.approve') }}</button>
            <button v-if="item.status === 'pending' || item.status === 'published'" class="btn btn-small" type="button" :disabled="busyId === item.id" @click="act(item, 'reject')">{{ t('comments.reject') }}</button>
            <button v-if="item.role !== 'owner' && item.status === 'published'" class="btn btn-small" type="button" @click="openReply(item)">{{ t('comments.reply') }}</button>
            <button v-if="item.role === 'owner' && item.status !== 'deleted'" class="btn btn-small" type="button" @click="openEdit(item)">{{ t('comments.edit') }}</button>
            <button v-if="item.status === 'published' && !item.parentId" class="btn btn-small" type="button" :disabled="busyId === item.id" @click="togglePin(item)">{{ item.pinned ? t('comments.unpin') : t('comments.pin') }}</button>
            <button v-if="item.status !== 'deleted'" class="btn btn-small btn-danger" type="button" :disabled="busyId === item.id" @click="act(item, 'delete')">{{ t('comments.delete') }}</button>
          </div>
          <form v-if="replyFor === item.id" class="reply-form" @submit.prevent="sendReply(item)">
            <textarea v-model="replyBody" class="input textarea" rows="3" maxlength="2000" :placeholder="t('comments.replyPlaceholder')"></textarea>
            <div class="reply-actions">
              <button class="btn btn-primary btn-small" type="submit" :disabled="replyBusy || !replyBody.trim()">{{ replyBusy ? t('common.sending') : t('comments.sendReply') }}</button>
              <button class="btn btn-small" type="button" @click="replyFor = null">{{ t('common.cancel') }}</button>
            </div>
          </form>
          <form v-if="editFor === item.id" class="reply-form" @submit.prevent="saveEdit(item)">
            <textarea v-model="editBody" class="input textarea" rows="3" maxlength="2000" :placeholder="t('comments.editPlaceholder')"></textarea>
            <div class="reply-actions">
              <button class="btn btn-primary btn-small" type="submit" :disabled="editBusy || !editBody.trim()">{{ editBusy ? t('common.sending') : t('comments.saveEdit') }}</button>
              <button class="btn btn-small" type="button" @click="editFor = null">{{ t('common.cancel') }}</button>
            </div>
          </form>
        </li>
      </ul>
      <div v-if="hasMore" class="load-more">
        <button class="btn" type="button" :disabled="loadingMore" @click="load(false)">{{ loadingMore ? t('common.loading') : t('comments.loadMore') }}</button>
      </div>
    </template>
  </div>
</template>
