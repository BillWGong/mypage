<script setup>
import { onMounted, ref, watch } from 'vue'
import { api } from '../api'
import { t } from '../i18n'
import { formatNumber } from '../format'

const range = ref('30d')
const loading = ref(true)
const error = ref(false)
const data = ref(null)

function rangeLabel(value) {
  return { '7d': 'likes.range7d', '30d': 'likes.range30d', '90d': 'likes.range90d' }[value]
}

async function load() {
  loading.value = true
  error.value = false
  try {
    data.value = await api(`/api/engagement/likes?range=${range.value}`)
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
        <p class="eyebrow">Engagement</p>
        <h1>{{ t('likes.title') }}</h1>
      </div>
      <div class="segmented" role="group">
        <button v-for="item in ['7d', '30d', '90d']" :key="item" class="segmented-btn" :class="{ active: range === item }" type="button" @click="range = item">{{ t(rangeLabel(item)) }}</button>
      </div>
    </div>

    <p v-if="loading" class="state-box">{{ t('common.loading') }}</p>
    <div v-else-if="error" class="state-box">
      <p>{{ t('common.error') }}</p>
      <button class="btn" type="button" @click="load">{{ t('common.retry') }}</button>
    </div>
    <template v-else-if="data">
      <p class="note">{{ t('likes.anomalies') }}: <strong>{{ formatNumber(data.anomalies) }}</strong></p>
      <section class="panel">
        <div class="table-wrap">
          <table class="table">
            <thead>
              <tr>
                <th>{{ t('common.article') }}</th>
                <th class="num">{{ t('likes.totalLikes') }}</th>
                <th class="num">{{ t('likes.newLikes') }}</th>
                <th class="num">{{ t('likes.views') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in data.rows" :key="row.articleId">
                <td>
                  <span class="cell-title">{{ row.title || row.articleId }}</span>
                  <span class="cell-sub">{{ row.articleId }}</span>
                </td>
                <td class="num">{{ formatNumber(row.totalLikes) }}</td>
                <td class="num">{{ formatNumber(row.newLikes) }}</td>
                <td class="num">{{ formatNumber(row.views) }}</td>
              </tr>
              <tr v-if="!data.rows.length"><td colspan="4" class="empty-state">{{ t('common.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
  </div>
</template>
