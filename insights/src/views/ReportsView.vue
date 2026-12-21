<script setup>
import { onMounted, ref } from 'vue'
import { api } from '../api'
import { t } from '../i18n'
import { formatDateTime } from '../format'

const items = ref([])
const loading = ref(true)
const error = ref(false)
const actionError = ref('')
const busyId = ref(null)

async function load() {
  loading.value = true
  error.value = false
  try {
    const data = await api('/api/reports?status=open')
    items.value = data.items
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

async function resolve(report, action) {
  if (action === 'delete' && !window.confirm(t('reports.deleteContent'))) return
  busyId.value = report.id
  actionError.value = ''
  try {
    await api(`/api/reports/${report.id}/resolve`, { method: 'POST', body: { action } })
    await load()
  } catch {
    actionError.value = t('common.error')
  } finally {
    busyId.value = null
  }
}

onMounted(load)
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">Engagement</p>
        <h1>{{ t('reports.title') }}</h1>
      </div>
      <button class="btn" type="button" @click="load">{{ t('common.refresh') }}</button>
    </div>

    <p v-if="actionError" class="form-error" role="alert">{{ actionError }}</p>
    <p v-if="loading" class="state-box">{{ t('common.loading') }}</p>
    <div v-else-if="error" class="state-box">
      <p>{{ t('common.error') }}</p>
      <button class="btn" type="button" @click="load">{{ t('common.retry') }}</button>
    </div>
    <p v-else-if="!items.length" class="state-box">{{ t('reports.empty') }}</p>
    <ul v-else class="moderation-list">
      <li v-for="report in items" :key="report.id" class="moderation-item">
        <div class="moderation-meta">
          <span class="badge badge-pending">{{ t(`reports.reason.${report.reason}`) }}</span>
          <span class="badge badge-plain">{{ t(`scope.${report.scope}`) }}</span>
          <span class="badge" :class="`badge-${report.commentStatus}`">{{ t(`status.${report.commentStatus}`) }}</span>
          <span class="muted small">{{ t('reports.reportedAt') }}: {{ formatDateTime(report.createdAt) }}</span>
        </div>
        <p v-if="report.scope === 'article'" class="moderation-article muted small">{{ report.articleTitle || report.articleId }} · #{{ report.commentId }}</p>
        <div class="comment-body" v-html="report.bodyHtml"></div>
        <div class="moderation-actions">
          <button class="btn btn-small btn-danger" type="button" :disabled="busyId === report.id" @click="resolve(report, 'delete')">{{ t('reports.deleteContent') }}</button>
          <button class="btn btn-small" type="button" :disabled="busyId === report.id" @click="resolve(report, 'dismiss')">{{ t('reports.dismiss') }}</button>
        </div>
      </li>
    </ul>
  </div>
</template>
