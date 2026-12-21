<script setup>
import { onMounted, ref, watch } from 'vue'
import { api } from '../api'
import { t } from '../i18n'
import { formatDateTime, formatNumber } from '../format'

const tab = ref('overview')
const status = ref(null)
const bouncesPolledAt = ref(0)
const loading = ref(true)
const error = ref(false)
const actionError = ref('')

const jobs = ref([])
const jobsHasMore = ref(false)
const jobsCursor = ref(null)
const jobsLoading = ref(false)
const filterStatus = ref('')
const filterKind = ref('')
const filterQuery = ref('')

const suppressions = ref([])
const supEmail = ref('')
const supReason = ref('manual')
const supDetail = ref('')
const busy = ref(false)

const jobStatuses = ['', 'queued', 'sending', 'sent', 'failed', 'cancelled']
const jobKinds = ['', 'verify_email', 'submission_received', 'comment_approved', 'verification_granted', 'verification_revoked', 'reply_visitor', 'reply_owner', 'comment_liked', 'manual', 'test']

async function loadStatus() {
  loading.value = true
  error.value = false
  try {
    const data = await api('/api/email/status')
    status.value = data.mail
    bouncesPolledAt.value = data.bouncesPolledAt || 0
    suppressions.value = data.mail?.recentSuppressions || []
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

async function loadJobs(reset = true) {
  if (reset) jobsLoading.value = true
  actionError.value = ''
  try {
    const params = new URLSearchParams()
    if (filterStatus.value) params.set('status', filterStatus.value)
    if (filterKind.value) params.set('kind', filterKind.value)
    if (filterQuery.value.trim()) params.set('q', filterQuery.value.trim())
    params.set('limit', '30')
    if (!reset && jobsCursor.value) params.set('cursor', String(jobsCursor.value))
    const data = await api(`/api/email/jobs?${params.toString()}`)
    jobs.value = reset ? (data.items || []) : [...jobs.value, ...(data.items || [])]
    jobsHasMore.value = Boolean(data.hasMore)
    jobsCursor.value = data.nextCursor || null
  } catch {
    actionError.value = t('common.error')
  } finally {
    jobsLoading.value = false
  }
}

async function jobAction(job, action) {
  actionError.value = ''
  try {
    await api(`/api/email/jobs/${job.id}/${action}`, { method: 'POST' })
    await loadJobs(true)
    await loadStatus()
  } catch (e) {
    actionError.value = e.message || t('common.error')
  }
}

async function addSuppression() {
  if (busy.value || !supEmail.value.trim()) return
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/email/suppressions', { method: 'POST', body: { email: supEmail.value.trim(), reason: supReason.value, detail: supDetail.value.trim() } })
    supEmail.value = ''
    supDetail.value = ''
    await loadStatus()
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    busy.value = false
  }
}

async function removeSuppression(email) {
  actionError.value = ''
  try {
    await api(`/api/email/suppressions?email=${encodeURIComponent(email)}`, { method: 'DELETE' })
    await loadStatus()
  } catch (e) {
    actionError.value = e.message || t('common.error')
  }
}

function yesNo(value) {
  return value ? t('common.yes') : t('common.no')
}

watch(tab, (value) => {
  if (value === 'queue' && !jobs.value.length) loadJobs(true)
})
watch([filterStatus, filterKind], () => loadJobs(true))
onMounted(loadStatus)
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">Email</p>
        <h1>{{ t('email.title') }}</h1>
      </div>
      <div class="head-actions">
        <RouterLink class="btn btn-primary" :to="{ name: 'compose' }">{{ t('nav.compose') }}</RouterLink>
        <RouterLink class="btn" :to="{ name: 'templates' }">{{ t('nav.templates') }}</RouterLink>
        <button class="btn" type="button" @click="tab === 'overview' ? loadStatus() : tab === 'queue' ? loadJobs(true) : loadStatus()">{{ t('common.refresh') }}</button>
      </div>
    </div>

    <div class="tabs">
      <button class="tab" :class="{ active: tab === 'overview' }" type="button" @click="tab = 'overview'">{{ t('email.tabOverview') }}</button>
      <button class="tab" :class="{ active: tab === 'queue' }" type="button" @click="tab = 'queue'">{{ t('email.tabQueue') }}</button>
      <button class="tab" :class="{ active: tab === 'suppressions' }" type="button" @click="tab = 'suppressions'">{{ t('email.tabSuppressions') }}</button>
    </div>

    <p v-if="actionError" class="form-error" role="alert">{{ actionError }}</p>

    <template v-if="tab === 'overview'">
      <p v-if="loading" class="state-box">{{ t('common.loading') }}</p>
      <div v-else-if="error" class="state-box">
        <p>{{ t('common.error') }}</p>
        <button class="btn" type="button" @click="loadStatus">{{ t('common.retry') }}</button>
      </div>
      <template v-else-if="status">
        <div class="stat-grid">
          <div class="stat"><span class="stat-label">{{ t('email.countQueued') }}</span><strong>{{ formatNumber(status.counts?.queued || 0) }}</strong></div>
          <div class="stat"><span class="stat-label">{{ t('email.countSent') }}</span><strong>{{ formatNumber(status.counts?.sent || 0) }}</strong></div>
          <div class="stat"><span class="stat-label">{{ t('email.countFailed') }}</span><strong>{{ formatNumber(status.counts?.failed || 0) }}</strong></div>
          <div class="stat"><span class="stat-label">{{ t('email.countCancelled') }}</span><strong>{{ formatNumber(status.counts?.cancelled || 0) }}</strong></div>
          <div class="stat"><span class="stat-label">{{ t('email.last24h') }} · {{ t('email.countSent') }}</span><strong>{{ formatNumber(status.last24h?.sent || 0) }}</strong></div>
        </div>

        <div class="system-grid">
          <section class="panel">
            <h2>{{ t('email.status') }}</h2>
            <dl class="kv">
              <dt>{{ t('email.smtpConfigured') }}</dt>
              <dd><span class="badge" :class="status.smtpConfigured ? 'badge-published' : 'badge-pending'">{{ yesNo(status.smtpConfigured) }}<template v-if="status.smtpConfigured"> · {{ status.smtpAddr }} ({{ status.smtpTls }})</template></span></dd>
              <dt>{{ t('email.workerEnabled') }}</dt>
              <dd><span class="badge" :class="status.workerEnabled ? 'badge-published' : 'badge-pending'">{{ yesNo(status.workerEnabled) }}</span></dd>
              <dt>{{ t('email.jmapConfigured') }}</dt>
              <dd><span class="badge" :class="status.jmapConfigured ? 'badge-published' : 'badge-pending'">{{ yesNo(status.jmapConfigured) }}</span></dd>
              <dt>{{ t('email.from') }}</dt><dd>{{ status.fromName }} &lt;{{ status.fromAddress }}&gt;</dd>
              <dt>{{ t('email.lastSend') }}</dt><dd>{{ status.lastSendAt ? formatDateTime(status.lastSendAt) : t('common.never') }}</dd>
              <dt>{{ t('email.lastError') }}</dt><dd>{{ status.lastError || '—' }}<template v-if="status.lastErrorAt"> · {{ formatDateTime(status.lastErrorAt) }}</template></dd>
              <dt>{{ t('email.bouncesPolled') }}</dt><dd>{{ bouncesPolledAt ? formatDateTime(bouncesPolledAt) : t('common.never') }}</dd>
            </dl>
          </section>

          <section class="panel">
            <h2>{{ t('email.limits') }}</h2>
            <dl class="kv">
              <dt>{{ t('email.limitHourly') }}</dt><dd>{{ status.limits?.hourly }}</dd>
              <dt>{{ t('email.limitDaily') }}</dt><dd>{{ status.limits?.daily }}</dd>
              <dt>{{ t('email.limitRecipHourly') }}</dt><dd>{{ status.limits?.recipientHourly }}</dd>
              <dt>{{ t('email.limitRecipDaily') }}</dt><dd>{{ status.limits?.recipientDaily }}</dd>
              <dt>{{ t('email.countSent') }} / {{ t('email.countFailed') }} ({{ t('email.last24h') }})</dt><dd>{{ status.last24h?.sent || 0 }} / {{ status.last24h?.failed || 0 }}</dd>
              <dt>{{ t('email.suppressions') }}</dt><dd>{{ status.suppressions || 0 }}</dd>
            </dl>
            <p class="muted small">{{ t('email.noSecrets') }}</p>
          </section>
        </div>
      </template>
    </template>

    <template v-else-if="tab === 'queue'">
      <div class="filters">
        <label class="field field-inline">
          <span>{{ t('email.queueStatus') }}</span>
          <select v-model="filterStatus" class="input">
            <option v-for="s in jobStatuses" :key="s" :value="s">{{ s || t('common.all') }}</option>
          </select>
        </label>
        <label class="field field-inline">
          <span>{{ t('email.queueKind') }}</span>
          <select v-model="filterKind" class="input">
            <option v-for="k in jobKinds" :key="k" :value="k">{{ k || t('common.all') }}</option>
          </select>
        </label>
        <form class="search-form" @submit.prevent="loadJobs(true)">
          <input v-model="filterQuery" class="input" type="search" :placeholder="t('email.queueSearch')" />
          <button class="btn" type="submit">{{ t('common.search') }}</button>
        </form>
      </div>
      <p v-if="jobsLoading" class="state-box">{{ t('common.loading') }}</p>
      <section v-else class="panel">
        <div class="table-wrap">
          <table class="table">
            <thead>
              <tr>
                <th>#</th>
                <th>{{ t('email.jobKind') }}</th>
                <th>{{ t('email.recipient') }}</th>
                <th>{{ t('common.status') }}</th>
                <th class="num">{{ t('email.attempts') }}</th>
                <th>{{ t('common.time') }}</th>
                <th>{{ t('email.lastErrorCol') }}</th>
                <th>{{ t('common.actions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="job in jobs" :key="job.id">
                <td class="small mono">{{ job.id }}</td>
                <td><span class="badge badge-plain">{{ job.kind }}</span></td>
                <td class="small">{{ job.recipient }}<template v-if="job.subject"><br><span class="muted">{{ job.subject }}</span></template></td>
                <td><span class="badge" :class="`badge-${job.status === 'sent' ? 'published' : job.status === 'failed' ? 'rejected' : job.status === 'cancelled' ? 'deleted' : 'pending'}`">{{ job.status }}</span></td>
                <td class="num">{{ job.attempts }} / {{ job.maxAttempts }}</td>
                <td class="small muted">{{ formatDateTime(job.createdAt) }}<template v-if="job.sentAt"><br>{{ formatDateTime(job.sentAt) }}</template></td>
                <td class="small error-text max-cell">{{ job.lastError || '—' }}</td>
                <td>
                  <div class="row-actions">
                    <button v-if="job.status === 'failed' || job.status === 'cancelled'" class="btn btn-small" type="button" @click="jobAction(job, 'retry')">{{ t('email.retry') }}</button>
                    <button v-if="job.status === 'queued'" class="btn btn-small" type="button" @click="jobAction(job, 'cancel')">{{ t('email.cancel') }}</button>
                  </div>
                </td>
              </tr>
              <tr v-if="!jobs.length"><td colspan="8" class="empty-state">{{ t('email.noJobs') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div v-if="jobsHasMore" class="load-more">
          <button class="btn" type="button" @click="loadJobs(false)">{{ t('comments.loadMore') }}</button>
        </div>
      </section>
    </template>

    <template v-else>
      <section class="panel">
        <h2>{{ t('email.suppressions') }}</h2>
        <form class="filters" @submit.prevent="addSuppression">
          <input v-model="supEmail" class="input" type="email" :placeholder="t('common.email')" required />
          <select v-model="supReason" class="input">
            <option value="manual">{{ t('email.reason.manual') }}</option>
            <option value="bounce">{{ t('email.reason.bounce') }}</option>
            <option value="complaint">{{ t('email.reason.complaint') }}</option>
          </select>
          <input v-model="supDetail" class="input" type="text" maxlength="200" :placeholder="t('common.note')" />
          <button class="btn btn-primary" type="submit" :disabled="busy">{{ t('email.addSuppression') }}</button>
        </form>
        <div class="table-wrap">
          <table class="table">
            <thead>
              <tr><th>{{ t('common.email') }}</th><th>{{ t('email.suppressionReason') }}</th><th>{{ t('common.note') }}</th><th>{{ t('common.time') }}</th><th></th></tr>
            </thead>
            <tbody>
              <tr v-for="s in suppressions" :key="s.email">
                <td class="small">{{ s.email }}</td>
                <td><span class="badge badge-danger">{{ t(`email.reason.${s.reason}`) }}</span></td>
                <td class="small">{{ s.detail || '—' }}</td>
                <td class="small muted">{{ formatDateTime(s.createdAt) }}</td>
                <td><button class="btn btn-small" type="button" @click="removeSuppression(s.email)">{{ t('email.remove') }}</button></td>
              </tr>
              <tr v-if="!suppressions.length"><td colspan="5" class="empty-state">{{ t('email.suppressionsEmpty') }}</td></tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
  </div>
</template>
