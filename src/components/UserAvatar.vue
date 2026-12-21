<script setup>
import { computed, ref, watch } from 'vue'
import { avatarUrl } from '../lib/identity'
import { resolveApiUrl } from '../lib/insights'

const props = defineProps({
  item: { type: Object, required: true },
  size: { type: Number, default: 34 },
})

const failed = ref(false)
const src = computed(() => {
  if (failed.value) return resolveApiUrl('/v1/avatars/default')
  return avatarUrl(props.item)
})

watch(() => props.item?.avatarUrl, () => {
  failed.value = false
})
</script>

<template>
  <img
    class="user-avatar"
    :src="src"
    :alt="item.nickname || 'Avatar'"
    :width="size"
    :height="size"
    :style="{ width: `${size}px`, height: `${size}px` }"
    loading="lazy"
    decoding="async"
    @error="failed = true"
  />
</template>
