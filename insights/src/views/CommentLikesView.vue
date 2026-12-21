<script setup>
import { onMounted, ref } from 'vue'
import { api } from '../api'
import { t } from '../i18n'
import { formatDateTime, formatNumber } from '../format'

const loading = ref(true)
const error = ref(false)
const total = ref(0)
const items = ref([])

async function load() {
  loading.value = true
  error.value = false
  try {
    const data = await api('/api/engagement/comment-likes?limit=100')
    total.value = Number(data.total) || 0
    items.value = data.items || []
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">Engagement</p>
        <h1>{{ t('commentLikes.title') }}</h1>
      </div>
      <button class="btn" type="button" @click="load">{{ t('common.refresh') }}</button>
    </div>

    <div class="stat-grid">
      <div class="stat">
        <span class="stat-label">{{ t('commentLikes.total') }}</span>
        <strong>{{ formatNumber(total) }}</strong>
      </div>
    </div>

    <p v-if="loading" class="state-box">{{ t('common.loading') }}</p>
    <div v-else-if="error" class="state-box">
      <p>{{ t('common.error') }}</p>
      <button class="btn" type="button" @click="load">{{ t('common.retry') }}</button>
    </div>
    <section v-else class="panel">
      <div class="panel-head"><h2>{{ t('commentLikes.recent') }}</h2></div>
      <div class="table-wrap">
        <table class="table">
          <thead>
            <tr>
              <th>{{ t('common.time') }}</th>
              <th>{{ t('commentLikes.visitor') }}</th>
              <th>{{ t('commentLikes.target') }}</th>
              <th class="num">{{ t('commentLikes.likeCount') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(it, idx) in items" :key="idx">
              <td class="small muted">{{ formatDateTime(it.createdAt) }}</td>
              <td>{{ it.visitorName || '—' }}</td>
              <td>
                <span class="badge badge-plain">{{ it.scope === 'guestbook' ? t('scope.guestbook') : t('scope.article') }}</span>
                <span class="small"> #{{ it.commentId }}<template v-if="it.articleId"> · {{ it.articleId }}</template></span>
              </td>
              <td class="num">{{ formatNumber(it.likeCount) }}</td>
            </tr>
            <tr v-if="!items.length"><td colspan="4" class="empty-state">{{ t('commentLikes.empty') }}</td></tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>
