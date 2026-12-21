<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { apiFetch } from '../lib/insights'
import { formatCount, routeLanguage, t } from '../lib/i18n'

const route = useRoute()
const lang = computed(() => routeLanguage(route))
const stats = ref(null)

onMounted(async () => {
  try {
    stats.value = await apiFetch('/v1/stats/site')
  } catch {
    // Stats are decorative; keep the footer clean when the API is unavailable.
  }
})
</script>

<template>
  <span v-if="stats" class="footer-stats">
    {{ t(lang, 'footer.views', { n: formatCount(stats.pv, lang) }) }} · {{ t(lang, 'footer.visitors', { n: formatCount(stats.uv, lang) }) }}
  </span>
</template>
