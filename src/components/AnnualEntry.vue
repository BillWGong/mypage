<script setup>
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { routeLanguage, t } from '../lib/i18n'

// 26:SELECTED — BillW's 2026 annual selections. The static export lives in
// public/26 (copied from the annual site's dist/build), so it is served from
// billw.top/26/. English is the default entry.
const SELECTED_PATH = '/26/'

const route = useRoute()
const lang = computed(() => routeLanguage(route))
const selectedUrl = computed(() => `${SELECTED_PATH}${lang.value === 'zh' ? '' : 'en/'}`)
</script>

<template>
  <section class="annual" aria-labelledby="annual-title">
    <a
      class="annual-card"
      :href="selectedUrl"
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
