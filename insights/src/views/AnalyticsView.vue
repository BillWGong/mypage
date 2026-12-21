<script setup>
import { onMounted, ref, watch } from 'vue'
import { api, downloadFile } from '../api'
import { t } from '../i18n'
import { daysAgoISO, formatNumber, isoDay, channelLabel, languageLabel } from '../format'
import LineChart from '../components/LineChart.vue'

const views = ['pages', 'articles', 'sources', 'languages']
const view = ref('pages')
const from = ref(daysAgoISO(30))
const to = ref(isoDay())
const loading = ref(true)
const error = ref(false)
const data = ref(null)
const exporting = ref(false)
const exportError = ref(false)

const detail = ref(null)
const detailLoading = ref(false)
const detailError = ref(false)

function viewLabel(value) {
  return { pages: 'analytics.viewPages', articles: 'analytics.viewArticles', sources: 'analytics.viewSources', languages: 'analytics.viewLanguages' }[value]
}

function setPreset(days) {
  from.value = daysAgoISO(days)
  to.value = isoDay()
  load()
}

async function load() {
  loading.value = true
  error.value = false
  detail.value = null
  try {
    const params = `view=${view.value}&from=${from.value}&to=${to.value}`
    data.value = await api(`/api/analytics?${params}`)
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

function switchView(next) {
  if (view.value === next) return
  view.value = next
  load()
}

async function exportCsv() {
  if (exporting.value) return
  exporting.value = true
  exportError.value = false
  try {
    await downloadFile(`/api/analytics/export?view=${view.value}&from=${from.value}&to=${to.value}`, `billw-insights-${view.value}-${from.value}-${to.value}.csv`)
  } catch {
    exportError.value = true
  } finally {
    exporting.value = false
  }
}

async function openArticle(id) {
  detailLoading.value = true
  detailError.value = false
  detail.value = null
  try {
    detail.value = await api(`/api/analytics/article?id=${encodeURIComponent(id)}&from=${from.value}&to=${to.value}`)
  } catch {
    detailError.value = true
  } finally {
    detailLoading.value = false
  }
}

function closeDetail() {
  detail.value = null
  detailError.value = false
}

watch(view, () => {
  detail.value = null
})
onMounted(load)
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">Analytics</p>
        <h1>{{ t('analytics.title') }}</h1>
      </div>
      <div class="head-actions">
        <button class="btn" type="button" :disabled="exporting" @click="exportCsv">{{ exporting ? t('common.exporting') : t('common.export') }}</button>
      </div>
    </div>

    <div class="filters">
      <div class="segmented" role="group">
        <button class="segmented-btn" type="button" @click="setPreset(7)">{{ t('analytics.preset7') }}</button>
        <button class="segmented-btn" type="button" @click="setPreset(30)">{{ t('analytics.preset30') }}</button>
        <button class="segmented-btn" type="button" @click="setPreset(90)">{{ t('analytics.preset90') }}</button>
      </div>
      <label class="field field-inline">
        <span>{{ t('analytics.from') }}</span>
        <input v-model="from" class="input" type="date" />
      </label>
      <label class="field field-inline">
        <span>{{ t('analytics.to') }}</span>
        <input v-model="to" class="input" type="date" />
      </label>
      <button class="btn btn-primary" type="button" @click="load">{{ t('analytics.apply') }}</button>
    </div>
    <p v-if="exportError" class="form-error">{{ t('common.error') }}</p>

    <div class="tabs" role="tablist">
      <button
        v-for="item in views"
        :key="item"
        class="tab"
        :class="{ active: view === item }"
        type="button"
        role="tab"
        :aria-selected="view === item"
        @click="switchView(item)"
      >{{ t(viewLabel(item)) }}</button>
    </div>

    <section v-if="detailLoading" class="panel state-box">{{ t('common.loading') }}</section>
    <section v-else-if="detailError" class="panel state-box">
      <p>{{ t('common.error') }}</p>
      <button class="btn" type="button" @click="closeDetail">{{ t('common.back') }}</button>
    </section>
    <section v-else-if="detail" class="panel detail-panel">
      <div class="panel-head">
        <div>
          <p class="eyebrow">{{ t('analytics.detailTitle') }}</p>
          <h2>{{ detail.title || detail.articleId }}</h2>
          <p class="muted small">{{ detail.titleZh || detail.articleId }} · {{ detail.from }} – {{ detail.to }}</p>
        </div>
        <button class="btn" type="button" @click="closeDetail">{{ t('common.back') }}</button>
      </div>
      <div class="stat-grid stat-grid-compact">
        <div class="stat"><span class="stat-label">{{ t('analytics.pv') }}</span><strong>{{ formatNumber(detail.range.pv) }}</strong></div>
        <div class="stat"><span class="stat-label">{{ t('common.uv') }}</span><strong>{{ formatNumber(detail.range.uv) }}</strong></div>
        <div class="stat"><span class="stat-label">{{ t('analytics.enPv') }}</span><strong>{{ formatNumber(detail.range.enPv) }}</strong></div>
        <div class="stat"><span class="stat-label">{{ t('analytics.zhPv') }}</span><strong>{{ formatNumber(detail.range.zhPv) }}</strong></div>
        <div class="stat"><span class="stat-label">{{ t('analytics.cumulative') }} PV</span><strong>{{ formatNumber(detail.cumulative.pv) }}</strong></div>
        <div class="stat"><span class="stat-label">{{ t('analytics.cumulative') }} UV</span><strong>{{ formatNumber(detail.cumulative.uv) }}</strong></div>
      </div>
      <h3>{{ t('analytics.dailyTrend') }}</h3>
      <LineChart :series="detail.series" :show-uv="false" />
      <h3>{{ t('analytics.sources') }}</h3>
      <div class="table-wrap">
        <table class="table table-narrow">
          <thead><tr><th>{{ t('analytics.channel') }}</th><th class="num">{{ t('analytics.pv') }}</th></tr></thead>
          <tbody>
            <tr v-for="row in detail.sources" :key="row.channel">
              <td>{{ t(channelLabel(row.channel)) }}</td>
              <td class="num">{{ formatNumber(row.pv) }}</td>
            </tr>
            <tr v-if="!detail.sources.length"><td colspan="2" class="empty-state">{{ t('common.empty') }}</td></tr>
          </tbody>
        </table>
      </div>
    </section>

    <p v-if="loading" class="state-box">{{ t('common.loading') }}</p>
    <div v-else-if="error" class="state-box">
      <p>{{ t('common.error') }}</p>
      <button class="btn" type="button" @click="load">{{ t('common.retry') }}</button>
    </div>
    <template v-else-if="data">
      <section v-if="view === 'pages'" class="panel">
        <div class="panel-head">
          <h2>{{ t('analytics.viewPages') }}</h2>
          <span class="muted small">{{ data.from }} – {{ data.to }} · {{ t('analytics.totalPv') }} {{ formatNumber(data.total) }}</span>
        </div>
        <div class="table-wrap">
          <table class="table">
            <thead><tr><th>{{ t('analytics.path') }}</th><th class="num">{{ t('common.pv') }}</th><th class="num">{{ t('analytics.share') }}</th></tr></thead>
            <tbody>
              <tr v-for="row in data.rows" :key="row.path">
                <td><code class="mono">{{ row.path }}</code></td>
                <td class="num">{{ formatNumber(row.pv) }}</td>
                <td class="num">{{ row.share }}%</td>
              </tr>
              <tr v-if="!data.rows.length"><td colspan="3" class="empty-state">{{ t('common.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
      </section>

      <section v-else-if="view === 'articles'" class="panel">
        <div class="panel-head">
          <h2>{{ t('analytics.viewArticles') }}</h2>
          <span class="muted small">{{ data.from }} – {{ data.to }} · {{ t('analytics.totalPv') }} {{ formatNumber(data.total) }}</span>
        </div>
        <p v-if="!data.rows.length" class="empty-state">{{ t('analytics.articlesEmpty') }}</p>
        <div v-else class="table-wrap">
          <table class="table">
            <thead>
              <tr>
                <th>{{ t('common.article') }}</th>
                <th class="num">{{ t('analytics.enPv') }}</th>
                <th class="num">{{ t('analytics.zhPv') }}</th>
                <th class="num">{{ t('common.pv') }}</th>
                <th class="num">{{ t('common.uv') }}</th>
                <th class="num">{{ t('common.likes') }}</th>
                <th class="num">{{ t('common.comments') }}</th>
                <th class="num">{{ t('analytics.totalPv') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in data.rows" :key="row.articleId">
                <td>
                  <button class="link-btn" type="button" @click="openArticle(row.articleId)">{{ row.title || row.articleId }}</button>
                  <span class="cell-sub">{{ row.articleId }}</span>
                </td>
                <td class="num">{{ formatNumber(row.enPv) }}</td>
                <td class="num">{{ formatNumber(row.zhPv) }}</td>
                <td class="num">{{ formatNumber(row.pv) }}</td>
                <td class="num">{{ formatNumber(row.uv) }}</td>
                <td class="num">{{ formatNumber(row.likes) }}</td>
                <td class="num">{{ formatNumber(row.comments) }}</td>
                <td class="num">{{ formatNumber(row.totalPv) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <section v-else-if="view === 'sources'" class="panel">
        <div class="panel-head">
          <h2>{{ t('analytics.viewSources') }}</h2>
          <span class="muted small">{{ data.from }} – {{ data.to }} · {{ formatNumber(data.total) }} PV</span>
        </div>
        <h3>{{ t('analytics.channels') }}</h3>
        <div class="table-wrap">
          <table class="table table-narrow">
            <thead><tr><th>{{ t('analytics.channel') }}</th><th class="num">{{ t('common.pv') }}</th><th class="num">{{ t('analytics.share') }}</th></tr></thead>
            <tbody>
              <tr v-for="row in data.channels" :key="row.channel">
                <td>{{ t(channelLabel(row.channel)) }}</td>
                <td class="num">{{ formatNumber(row.pv) }}</td>
                <td class="num">{{ row.share }}%</td>
              </tr>
              <tr v-if="!data.channels.length"><td colspan="3" class="empty-state">{{ t('common.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
        <h3>{{ t('analytics.referrers') }}</h3>
        <div class="table-wrap">
          <table class="table table-narrow">
            <thead><tr><th>{{ t('analytics.referrerHost') }}</th><th class="num">{{ t('common.pv') }}</th></tr></thead>
            <tbody>
              <tr v-for="row in data.referrers" :key="row.host">
                <td>{{ row.host }}</td>
                <td class="num">{{ formatNumber(row.pv) }}</td>
              </tr>
              <tr v-if="!data.referrers.length"><td colspan="2" class="empty-state">{{ t('common.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
        <p class="muted small">{{ t('analytics.rawNote', { from: data.rawFrom, to: data.to }) }}</p>
      </section>

      <section v-else-if="view === 'languages'" class="panel">
        <div class="panel-head">
          <h2>{{ t('analytics.viewLanguages') }}</h2>
          <span class="muted small">{{ data.from }} – {{ data.to }} · {{ t('analytics.totalPv') }} {{ formatNumber(data.total) }}</span>
        </div>
        <div class="table-wrap">
          <table class="table table-narrow">
            <thead><tr><th>{{ t('analytics.language') }}</th><th class="num">{{ t('common.pv') }}</th><th class="num">{{ t('analytics.share') }}</th></tr></thead>
            <tbody>
              <tr v-for="row in data.rows" :key="row.language">
                <td>{{ t(languageLabel(row.language)) }}</td>
                <td class="num">{{ formatNumber(row.pv) }}</td>
                <td class="num">{{ row.share }}%</td>
              </tr>
              <tr v-if="!data.rows.length"><td colspan="3" class="empty-state">{{ t('common.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
  </div>
</template>
