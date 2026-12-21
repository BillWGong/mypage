<script setup>
import { computed } from 'vue'
import { t } from '../lib/i18n'

const props = defineProps({
  item: { type: Object, required: true },
  language: { type: String, default: 'en' },
})

const tip = computed(() => t(props.language, 'comments.verifiedTip'))
</script>

<template>
  <span v-if="item.owner || item.verified" class="identity-badges">
    <span v-if="item.owner" class="badge-owner">{{ t(language, 'comments.owner') }}</span>
    <span v-if="item.verified" class="badge-verified" role="img" :title="tip" :aria-label="tip">
      <svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true" focusable="false">
        <path d="M12 1.8l2.5 2.1 3.2-.4 1.1 3 2.9 1.4-.9 3.1 1.6 2.8-2.4 2.1-.1 3.2-3.2.4-1.9 2.6-2.8-1.1-2.8 1.1-1.9-2.6-3.2-.4-.1-3.2-2.4-2.1L3.2 12l-.9-3.1 2.9-1.4 1.1-3 3.2.4L12 1.8z" fill="#2f6fed" />
        <path d="M8.1 12.2l2.7 2.7 5.1-5.2" fill="none" stroke="#ffffff" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
    </span>
  </span>
</template>
