<script setup>
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { routeLanguage, t } from '../lib/i18n'

// 26:SELECTED — BillW's 2026 annual selections. English is the default entry
// (billw.top defaults to English); update the origin here once a custom
// domain is bound to the annual site.
const SELECTED_ORIGIN = 'https://37s29qmmiook0irwxit.traesite.cn/'

const route = useRoute()
const lang = computed(() => routeLanguage(route))
const selectedUrl = computed(() => `${SELECTED_ORIGIN}${lang.value === 'zh' ? '' : 'en/'}`)
</script>

<template>
  <section class="annual" aria-labelledby="annual-title">
    <a
      class="annual-card"
      :href="selectedUrl"
      target="_blank"
      rel="noopener noreferrer"
      :lang="lang === 'zh' ? 'zh-CN' : 'en'"
      :aria-label="t(lang, 'annual.aria')"
    >
      <span class="annual-year" aria-hidden="true">26</span>
      <span class="annual-body">
        <span class="annual-eyebrow">{{ t(lang, 'annual.eyebrow') }}</span>
        <span id="annual-title" class="annual-title">26:SELECTED</span>
        <span class="annual-deck">{{ t(lang, 'annual.deck') }}</span>
        <span class="annual-enter">
          {{ t(lang, 'annual.enter') }}
          <span class="annual-arrow" aria-hidden="true">→</span>
        </span>
      </span>
    </a>
  </section>
</template>
