<script setup>
import { onMounted, ref, watch } from 'vue'
import { getArticleStats } from '../lib/insights'
import { formatCount, t } from '../lib/i18n'

const props = defineProps({
  articleId: { type: String, required: true },
  language: { type: String, required: true },
})

const views = ref(null)

async function load() {
  if (typeof window === 'undefined') return
  views.value = null
  try {
    const stats = await getArticleStats(props.articleId)
    views.value = Number(stats?.pv) || 0
  } catch {
    // Reading count is auxiliary; stay hidden when the API is unavailable.
  }
}

onMounted(load)
watch(() => props.articleId, load)
</script>

<template>
  <span v-if="views !== null" class="essay-views" :lang="language === 'zh' ? 'zh-CN' : 'en'">
    · {{ t(language, 'stats.views', { n: formatCount(views, language) }) }}
  </span>
</template>
