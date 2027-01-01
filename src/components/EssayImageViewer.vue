<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../lib/i18n'

const props = defineProps({
  images: { type: Array, required: true },
  index: { type: Number, required: true },
  language: { type: String, default: 'en' },
})
const emit = defineEmits(['update:index', 'close'])

const root = ref(null)
const closeButton = ref(null)
let lastActive = null
let previousOverflow = ''
let touchStart = null

const current = computed(() => props.images[props.index] ?? props.images[0])
const total = computed(() => props.images.length)
const multiple = computed(() => total.value > 1)

function preload(offset) {
  const target = props.images[props.index + offset]
  if (!target) return
  const image = new Image()
  image.src = target.src
}

function step(delta) {
  if (!multiple.value) return
  const next = (props.index + delta + total.value) % total.value
  emit('update:index', next)
}

function close() {
  emit('close')
}

function onKeydown(event) {
  if (event.key === 'Escape') {
    event.preventDefault()
    close()
    return
  }
  if (event.key === 'ArrowLeft') {
    event.preventDefault()
    step(-1)
    return
  }
  if (event.key === 'ArrowRight') {
    event.preventDefault()
    step(1)
    return
  }
  if (event.key !== 'Tab') return
  const focusable = [...(root.value?.querySelectorAll('button:not([disabled])') ?? [])]
  if (!focusable.length) return
  const first = focusable[0]
  const last = focusable[focusable.length - 1]
  if (event.shiftKey && document.activeElement === first) {
    event.preventDefault()
    last.focus()
  } else if (!event.shiftKey && document.activeElement === last) {
    event.preventDefault()
    first.focus()
  }
}

function onTouchStart(event) {
  const touch = event.changedTouches?.[0]
  if (touch) touchStart = { x: touch.clientX, y: touch.clientY }
}

function onTouchEnd(event) {
  if (!touchStart) return
  const touch = event.changedTouches?.[0]
  if (!touch) return
  const dx = touch.clientX - touchStart.x
  const dy = touch.clientY - touchStart.y
  touchStart = null
  if (Math.abs(dx) < 48 || Math.abs(dx) < Math.abs(dy) * 1.2) return
  step(dx < 0 ? 1 : -1)
}

onMounted(async () => {
  lastActive = document.activeElement
  previousOverflow = document.documentElement.style.overflow
  document.documentElement.style.overflow = 'hidden'
  document.addEventListener('keydown', onKeydown)
  await nextTick()
  closeButton.value?.focus()
  preload(1)
  preload(-1)
})

onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKeydown)
  document.documentElement.style.overflow = previousOverflow
  // Returning focus without scrolling keeps the reading position intact.
  if (lastActive && typeof lastActive.focus === 'function') {
    lastActive.focus({ preventScroll: true })
  }
})

watch(
  () => props.index,
  () => {
    preload(1)
    preload(-1)
  },
)
</script>

<template>
  <Teleport to="body">
    <div
      ref="root"
      class="viewer"
      role="dialog"
      aria-modal="true"
      :aria-label="t(language, 'viewer.label')"
      @click.self="close"
    >
      <div class="viewer-top">
        <span class="viewer-count" aria-hidden="true">{{ index + 1 }} / {{ total }}</span>
        <button ref="closeButton" class="viewer-btn viewer-close" type="button" :aria-label="t(language, 'viewer.close')" @click="close">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true">
            <path d="M6 6l12 12M18 6 6 18" />
          </svg>
        </button>
      </div>

      <div
        class="viewer-stage"
        @click.self="close"
        @touchstart.passive="onTouchStart"
        @touchend.passive="onTouchEnd"
      >
        <button
          v-if="multiple"
          class="viewer-btn viewer-nav viewer-prev"
          type="button"
          :aria-label="t(language, 'viewer.prev')"
          @click="step(-1)"
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M14.5 5.5 8 12l6.5 6.5" />
          </svg>
        </button>

        <figure class="viewer-figure">
          <img :key="current.src" class="viewer-img" :src="current.src" :alt="current.alt" decoding="async" />
          <figcaption v-if="current.alt" class="viewer-caption">{{ current.alt }}</figcaption>
        </figure>

        <button
          v-if="multiple"
          class="viewer-btn viewer-nav viewer-next"
          type="button"
          :aria-label="t(language, 'viewer.next')"
          @click="step(1)"
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M9.5 5.5 16 12l-6.5 6.5" />
          </svg>
        </button>
      </div>
    </div>
  </Teleport>
</template>
