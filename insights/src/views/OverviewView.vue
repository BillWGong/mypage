<script setup>
import { onMounted, ref, watch } from 'vue'
import { api } from '../api'
import { t } from '../i18n'
import { formatNumber } from '../format'
import LineChart from '../components/LineChart.vue'

const ranges = ['today', '7d', '30d', '90d']
const range = ref('30d')
const loading = ref(true)
const error = ref(false)
const data = ref(null)

function rangeLabel(value) {
  return { today: 'overview.rangeToday', '7d': 'overview.range7d', '30d': 'overview.range30d', '90d': 'overview.range90d' }[value]
}

function articleTitle(row) {
  return row.title || row.articleId
}

async function load() {
  loading.value = true
  error.value = false
  try {
    data.value = await api(`/api/overview?range=${range.value}`)
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

watch(range, load)
onMounted(load)
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">Overview</p>
        <h1>{{ t('overview.title') }}</h1>
      </div>
      <div class="segmented" role="group">
        <button
          v-for="item in ranges"
          :key="item"
          class="segmented-btn"
          :class="{ active: range === item }"
          type="button"
          @click="range = item"
        >{{ t(rangeLabel(item)) }}</button>
      </div>
    </div>

    <p v-if="loading" class="state-box">{{ t('common.loading') }}</p>
    <div v-else-if="error" class="state-box">
      <p>{{ t('common.error') }}</p>
      <button class="btn" type="button" @click="load">{{ t('common.retry') }}</button>
    </div>
    <template v-else-if="data">
      <section class="stat-grid">
        <div class="stat">
          <span class="stat-label">{{ t('overview.totalPv') }}</span>
          <strong>{{ formatNumber(data.totals.pv) }}</strong>
        </div>
        <div class="stat">
          <span class="stat-label">{{ t('overview.totalUv') }}</span>
          <strong>{{ formatNumber(data.totals.uv) }}</strong>
        </div>
        <div class="stat">
          <span class="stat-label">{{ t('overview.todayPv') }}</span>
          <strong>{{ formatNumber(data.today.pv) }}</strong>
        </div>
        <div class="stat">
          <span class="stat-label">{{ t('overview.todayUv') }}</span>
          <strong>{{ formatNumber(data.today.uv) }}</strong>
        </div>
        <div class="stat">
          <span class="stat-label">{{ t('overview.rangePv') }} · {{ t(rangeLabel(range)) }}</span>
          <strong>{{ formatNumber(data.range.pv) }}</strong>
        </div>
        <div class="stat">
          <span class="stat-label">{{ t('overview.rangeUv') }} · {{ t(rangeLabel(range)) }}</span>
          <strong>{{ formatNumber(data.range.uv) }}</strong>
        </div>
      </section>

      <section class="panel">
        <div class="panel-head">
          <h2>{{ t('overview.trend') }}</h2>
          <span class="muted small">{{ data.range.from }} – {{ data.range.to }}</span>
        </div>
        <LineChart :series="data.series" />
      </section>

      <section class="activity-grid">
        <RouterLink class="activity" to="/engagement/likes">
          <span>{{ t('overview.newLikes') }}</span>
          <strong>{{ formatNumber(data.newLikes) }}</strong>
        </RouterLink>
        <RouterLink class="activity" to="/engagement/comments">
          <span>{{ t('overview.newComments') }}</span>
          <strong>{{ formatNumber(data.newComments) }}</strong>
        </RouterLink>
        <RouterLink class="activity" to="/engagement/guestbook">
          <span>{{ t('overview.newGuestbook') }}</span>
          <strong>{{ formatNumber(data.newGuestbook) }}</strong>
        </RouterLink>
        <RouterLink class="activity" to="/engagement/moderation">
          <span>{{ t('overview.pending') }}</span>
          <strong>{{ formatNumber(data.pending) }}</strong>
        </RouterLink>
        <RouterLink class="activity" to="/engagement/reports">
          <span>{{ t('overview.openReports') }}</span>
          <strong>{{ formatNumber(data.openReports) }}</strong>
        </RouterLink>
      </section>

      <section class="panel">
        <div class="panel-head">
          <h2>{{ t('overview.topArticles') }}</h2>
        </div>
        <p v-if="!data.topArticles.length" class="empty-state">{{ t('overview.noArticles') }}</p>
        <div v-else class="table-wrap">
          <table class="table">
            <thead>
              <tr>
                <th>{{ t('overview.article') }}</th>
                <th class="num">{{ t('overview.rangeViews') }}</th>
                <th class="num">{{ t('overview.rangeVisitors') }}</th>
                <th class="num">{{ t('overview.totalViews') }}</th>
                <th class="num">{{ t('overview.totalVisitors') }}</th>
                <th class="num">{{ t('common.likes') }}</th>
                <th class="num">{{ t('common.comments') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in data.topArticles" :key="row.articleId">
                <td>
                  <span class="cell-title">{{ articleTitle(row) }}</span>
                  <span class="cell-sub">{{ row.articleId }}</span>
                </td>
                <td class="num">{{ formatNumber(row.rangePv) }}</td>
                <td class="num">{{ formatNumber(row.rangeUv) }}</td>
                <td class="num">{{ formatNumber(row.totalPv) }}</td>
                <td class="num">{{ formatNumber(row.totalUv) }}</td>
                <td class="num">{{ formatNumber(row.likes) }}</td>
                <td class="num">{{ formatNumber(row.comments) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
  </div>
</template>
