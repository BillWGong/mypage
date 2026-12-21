<script setup>
import { onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'
import { t } from '../i18n'
import { formatDateTime, formatNumber } from '../format'

const router = useRouter()
const items = ref([])
const loading = ref(true)
const error = ref(false)
const query = ref('')
const filter = ref('all')
const detail = ref(null)
const detailLoading = ref(false)
const noteDraft = ref('')
const reasonDraft = ref('')
const actionError = ref('')
const busy = ref(false)

const filters = ['all', 'verified', 'unverified', 'email_unverified', 'disabled']

function filterLabel(value) {
  return {
    all: 'visitors.filterAll', verified: 'visitors.filterVerified', unverified: 'visitors.filterUnverified',
    email_unverified: 'visitors.filterEmailUnverified', disabled: 'visitors.filterDisabled',
  }[value] || value
}

async function load() {
  loading.value = true
  error.value = false
  try {
    const params = new URLSearchParams()
    if (query.value.trim()) params.set('q', query.value.trim())
    params.set('filter', filter.value)
    params.set('limit', '100')
    const data = await api(`/api/visitors?${params.toString()}`)
    items.value = data.items || []
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

async function open(id) {
  if (detail.value?.id === id) {
    detail.value = null
    return
  }
  detailLoading.value = true
  actionError.value = ''
  try {
    detail.value = await api(`/api/visitors/${id}`)
    noteDraft.value = detail.value.adminNote || ''
    reasonDraft.value = ''
  } catch {
    actionError.value = t('visitors.errAction')
  } finally {
    detailLoading.value = false
  }
}

async function refreshDetail() {
  if (!detail.value) return
  detail.value = await api(`/api/visitors/${detail.value.id}`)
  noteDraft.value = detail.value.adminNote || ''
}

async function grant(verified) {
  if (!detail.value || busy.value) return
  busy.value = true
  actionError.value = ''
  try {
    detail.value = await api(`/api/visitors/${detail.value.id}/verification`, { method: 'POST', body: { verified, note: '' } })
    await load()
  } catch {
    actionError.value = t('visitors.errAction')
  } finally {
    busy.value = false
  }
}

async function saveNote() {
  if (!detail.value || busy.value) return
  busy.value = true
  actionError.value = ''
  try {
    detail.value = await api(`/api/visitors/${detail.value.id}`, { method: 'PATCH', body: { adminNote: noteDraft.value } })
  } catch {
    actionError.value = t('visitors.errAction')
  } finally {
    busy.value = false
  }
}

async function toggleDisabled() {
  if (!detail.value || busy.value) return
  busy.value = true
  actionError.value = ''
  try {
    detail.value = await api(`/api/visitors/${detail.value.id}/disabled`, {
      method: 'POST',
      body: { disabled: !detail.value.disabledAt, reason: reasonDraft.value },
    })
    await load()
  } catch {
    actionError.value = t('visitors.errAction')
  } finally {
    busy.value = false
  }
}

async function removeVisitor() {
  if (!detail.value || busy.value) return
  if (!window.confirm(t('visitors.deleteConfirm'))) return
  busy.value = true
  actionError.value = ''
  try {
    await api(`/api/visitors/${detail.value.id}/delete`, { method: 'POST', body: { confirm: true } })
    detail.value = null
    await load()
  } catch {
    actionError.value = t('visitors.errAction')
  } finally {
    busy.value = false
  }
}

function emailVisitor() {
  if (!detail.value) return
  router.push({ name: 'compose', query: { to: detail.value.email, name: detail.value.displayName } })
}

function prefsSummary(prefs) {
  if (!prefs) return '—'
  if (prefs.allPaused) return '⏸ paused'
  const on = []
  if (prefs.replies) on.push('replies')
  if (prefs.likes) on.push('likes')
  if (prefs.moderation) on.push('moderation')
  if (prefs.account) on.push('account')
  return on.length ? on.join(', ') : '—'
}

watch(filter, load)
onMounted(load)
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">Identity</p>
        <h1>{{ t('visitors.title') }}</h1>
      </div>
      <button class="btn" type="button" @click="load">{{ t('common.refresh') }}</button>
    </div>

    <div class="filters">
      <label class="field field-inline">
        <span>{{ t('common.status') }}</span>
        <select v-model="filter" class="input">
          <option v-for="f in filters" :key="f" :value="f">{{ t(filterLabel(f)) }}</option>
        </select>
      </label>
      <form class="search-form" @submit.prevent="load">
        <input v-model="query" class="input" type="search" :placeholder="t('visitors.searchPlaceholder')" />
        <button class="btn" type="submit">{{ t('common.search') }}</button>
      </form>
    </div>

    <p v-if="actionError" class="form-error" role="alert">{{ actionError }}</p>

    <div class="split-layout">
      <section class="panel">
        <div class="table-wrap">
          <table class="table">
            <thead>
              <tr>
                <th>{{ t('visitors.colVisitor') }}</th>
                <th>{{ t('visitors.emailVerified') }}</th>
                <th>{{ t('visitors.manualVerified') }}</th>
                <th class="num">{{ t('visitors.colCounts') }}</th>
                <th>{{ t('visitors.joined') }}</th>
              </tr>
            </thead>
            <tbody>
              <template v-if="loading">
                <tr><td colspan="5" class="empty-state">{{ t('common.loading') }}</td></tr>
              </template>
              <template v-else-if="error">
                <tr><td colspan="5" class="empty-state">{{ t('common.error') }} <button class="btn btn-small" type="button" @click="load">{{ t('common.retry') }}</button></td></tr>
              </template>
              <template v-else-if="!items.length">
                <tr><td colspan="5" class="empty-state">{{ t('visitors.empty') }}</td></tr>
              </template>
              <template v-else>
                <tr v-for="item in items" :key="item.id" class="row-click" :class="{ 'row-selected': detail && detail.id === item.id }" @click="open(item.id)">
                  <td>
                    <span class="visitor-cell">
                      <img class="admin-avatar" :src="item.avatarUrl" alt="" width="28" height="28" loading="lazy" />
                      <span>
                        <span class="cell-title">{{ item.displayName }}</span>
                        <span class="cell-sub">{{ item.email }}</span>
                      </span>
                    </span>
                  </td>
                  <td>
                    <span class="badge" :class="item.emailVerifiedAt ? 'badge-published' : 'badge-pending'">{{ item.emailVerifiedAt ? t('visitors.emailOk') : t('visitors.emailPending') }}</span>
                  </td>
                  <td>
                    <span v-if="item.disabledAt" class="badge badge-danger">{{ t('visitors.disabled') }}</span>
                    <span v-else class="badge" :class="item.verifiedAt ? 'badge-verified' : 'badge-plain'">{{ item.verifiedAt ? t('visitors.badgeGranted') : t('visitors.badgeNone') }}</span>
                  </td>
                  <td class="num">{{ formatNumber(item.commentCount) }} / {{ formatNumber(item.guestbookCount) }} / {{ formatNumber(item.likeCount) }}</td>
                  <td class="small muted">{{ formatDateTime(item.createdAt) }}</td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>
      </section>

      <section v-if="detail" class="panel detail-panel">
        <div class="panel-head">
          <h2>{{ t('visitors.detail') }}</h2>
          <button class="btn btn-small" type="button" @click="detail = null">{{ t('common.close') }}</button>
        </div>
        <div class="detail-head">
          <img class="admin-avatar admin-avatar-lg" :src="detail.avatarUrl" alt="" width="48" height="48" />
          <div>
            <strong class="detail-name">{{ detail.displayName }}</strong>
            <p class="muted small">{{ detail.email }}</p>
            <p class="badge-row">
              <span class="badge" :class="detail.emailVerifiedAt ? 'badge-published' : 'badge-pending'">{{ t('visitors.emailVerified') }}: {{ detail.emailVerifiedAt ? t('visitors.emailOk') : t('visitors.emailPending') }}</span>
              <span v-if="detail.verifiedAt" class="badge badge-verified">{{ t('visitors.manualVerified') }} · {{ formatDateTime(detail.verifiedAt) }}</span>
              <span v-if="detail.disabledAt" class="badge badge-danger">{{ t('visitors.disabled') }}</span>
            </p>
          </div>
        </div>

        <dl class="kv">
          <dt>{{ t('common.created') }}</dt><dd>{{ formatDateTime(detail.createdAt) }}</dd>
          <dt>{{ t('visitors.lastSeen') }}</dt><dd>{{ detail.lastSeenAt ? formatDateTime(detail.lastSeenAt) : '—' }}</dd>
          <dt>{{ t('visitors.prefs') }}</dt><dd>{{ prefsSummary(detail.prefs) }}</dd>
          <dt>{{ t('visitors.gravatar') }}</dt><dd>{{ detail.gravatarEnabled ? t('common.yes') : t('common.no') }}</dd>
          <dt>{{ t('visitors.colCounts') }}</dt><dd>{{ detail.commentCount }} / {{ detail.guestbookCount }} / {{ detail.likeCount }} (♥ {{ detail.receivedLikes }})</dd>
        </dl>

        <div class="moderation-actions">
          <button v-if="!detail.verifiedAt" class="btn btn-small btn-primary" type="button" :disabled="busy" @click="grant(true)">{{ t('visitors.grant') }}</button>
          <button v-else class="btn btn-small btn-danger" type="button" :disabled="busy" @click="grant(false)">{{ t('visitors.revoke') }}</button>
          <button class="btn btn-small" type="button" @click="emailVisitor">{{ t('visitors.sendEmail') }}</button>
          <button class="btn btn-small" :class="{ 'btn-danger': !detail.disabledAt }" type="button" :disabled="busy" @click="toggleDisabled">{{ detail.disabledAt ? t('visitors.enable') : t('visitors.disable') }}</button>
          <button class="btn btn-small btn-danger" type="button" :disabled="busy" @click="removeVisitor">{{ t('visitors.deleteVisitor') }}</button>
        </div>
        <div v-if="!detail.disabledAt" class="inline-form">
          <input v-model="reasonDraft" class="input" type="text" maxlength="200" :placeholder="t('visitors.disableReason')" />
        </div>

        <h3>{{ t('common.note') }}</h3>
        <div class="inline-form">
          <input v-model="noteDraft" class="input" type="text" maxlength="500" :placeholder="t('visitors.notePlaceholder')" />
          <button class="btn btn-small" type="button" :disabled="busy" @click="saveNote">{{ t('visitors.saveNote') }}</button>
        </div>

        <h3>{{ t('visitors.interactions') }}</h3>
        <ul class="mini-list">
          <li v-for="it in detail.interactions" :key="it.id">
            <span class="badge badge-plain">{{ t(`scope.${it.scope}`) }}</span>
            <span class="badge" :class="`badge-${it.status}`">{{ t(`status.${it.status}`) }}</span>
            <span v-if="it.pinned" class="badge badge-verified">{{ t('comments.pinnedBadge') }}</span>
            <span class="small muted">#{{ it.id }} · {{ formatDateTime(it.createdAt) }}</span>
            <p class="mini-body">{{ it.body }}</p>
          </li>
          <li v-if="!detail.interactions.length" class="muted small">{{ t('common.empty') }}</li>
        </ul>

        <h3>{{ t('visitors.history') }}</h3>
        <ul class="mini-list">
          <li v-for="h in detail.history" :key="h.id">
            <span class="badge" :class="h.action === 'grant' ? 'badge-verified' : 'badge-rejected'">{{ t(`verification.action${h.action === 'grant' ? 'Grant' : 'Revoke'}`) }}</span>
            <span class="small muted">{{ formatDateTime(h.createdAt) }} · {{ h.adminUser }}</span>
            <span v-if="h.note" class="small"> · {{ h.note }}</span>
          </li>
          <li v-if="!detail.history.length" class="muted small">{{ t('verification.empty') }}</li>
        </ul>

        <h3>{{ t('visitors.emails') }}</h3>
        <ul class="mini-list">
          <li v-for="m in detail.recentEmails" :key="m.id">
            <span class="badge badge-plain">{{ m.kind }}</span>
            <span class="badge" :class="`badge-${m.status === 'sent' ? 'published' : m.status === 'failed' ? 'rejected' : m.status === 'cancelled' ? 'deleted' : 'pending'}`">{{ m.status }}</span>
            <span class="small muted">#{{ m.id }} · {{ formatDateTime(m.createdAt) }} · {{ t('email.attempts') }} {{ m.attempts }}</span>
            <span v-if="m.lastError" class="small error-text"> · {{ m.lastError }}</span>
          </li>
          <li v-if="!detail.recentEmails.length" class="muted small">{{ t('common.empty') }}</li>
        </ul>
      </section>
      <section v-else-if="detailLoading" class="panel detail-panel"><p class="state-box">{{ t('common.loading') }}</p></section>
    </div>
  </div>
</template>
