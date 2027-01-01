<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'

const props = defineProps({
  url: { type: String, required: true },
  title: { type: String, required: true },
  qrSrc: { type: String, required: true },
})

const copied = ref('') // '' | 'copied' | 'failed'
const canShare = ref(false)
const qrOpen = ref(false)
const qrTrigger = ref(null)
const qrDialog = ref(null)
const qrClose = ref(null)
const manualInput = ref(null)
let resetTimer

const xShareUrl = computed(
  () => `https://x.com/intent/post?text=${encodeURIComponent(props.title)}&url=${encodeURIComponent(props.url)}`,
)

onMounted(() => {
  canShare.value = typeof navigator !== 'undefined' && typeof navigator.share === 'function'
})
onUnmounted(() => {
  clearTimeout(resetTimer)
  unlockScroll()
})

function legacyCopy(value) {
  const area = document.createElement('textarea')
  area.value = value
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.top = '-1000px'
  document.body.appendChild(area)
  area.select()
  try {
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    area.remove()
  }
}

function resetFeedback() {
  clearTimeout(resetTimer)
  resetTimer = setTimeout(() => {
    copied.value = ''
  }, 3200)
}

async function copyLink() {
  clearTimeout(resetTimer)
  let ok = false
  try {
    await navigator.clipboard.writeText(props.url)
    ok = true
  } catch {
    ok = legacyCopy(props.url)
  }
  copied.value = ok ? 'copied' : 'failed'
  resetFeedback()
  if (!ok) {
    await nextTick()
    manualInput.value?.focus()
    manualInput.value?.select()
  }
}

async function nativeShare() {
  try {
    await navigator.share({ title: props.title, url: props.url })
  } catch {
    // Dismissing the share sheet is not an error.
  }
}

let scrollLocked = false
function lockScroll() {
  if (scrollLocked) return
  scrollLocked = true
  document.documentElement.style.overflow = 'hidden'
}
function unlockScroll() {
  if (!scrollLocked) return
  scrollLocked = false
  document.documentElement.style.overflow = ''
}

async function openQr() {
  qrOpen.value = true
  lockScroll()
  await nextTick()
  qrClose.value?.focus()
}

function closeQr() {
  if (!qrOpen.value) return
  qrOpen.value = false
  unlockScroll()
  qrTrigger.value?.focus()
}

function onQrKeydown(event) {
  if (event.key === 'Escape') {
    event.preventDefault()
    closeQr()
    return
  }
  if (event.key !== 'Tab') return
  // The dialog has a single focusable control: keep focus inside it.
  const focusable = [...(qrDialog.value?.querySelectorAll('button, [href], input, [tabindex]:not([tabindex="-1"])') ?? [])]
  if (!focusable.length) return
  event.preventDefault()
  focusable[0].focus()
}
</script>

<template>
  <div class="essay-share">
    <button class="essay-tool share-btn" :class="{ 'is-copied': copied === 'copied' }" type="button" @click="copyLink">
      <svg v-if="copied === 'copied'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="m5 12.5 4.2 4.2L19 7" />
      </svg>
      <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M10.2 13.8a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1.4 1.4" />
        <path d="M13.8 10.2a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1.4-1.4" />
      </svg>
      <span>{{ copied === 'copied' ? 'Copied' : 'Copy link' }}</span>
    </button>

    <button
      ref="qrTrigger"
      class="essay-tool share-btn"
      type="button"
      aria-haspopup="dialog"
      :aria-expanded="qrOpen ? 'true' : 'false'"
      @click="openQr"
    >
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <rect x="4" y="4" width="6" height="6" rx="1" />
        <rect x="14" y="4" width="6" height="6" rx="1" />
        <rect x="4" y="14" width="6" height="6" rx="1" />
        <path d="M14 14h2.5v2.5H14zM17.5 17.5H20V20h-2.5zM14 20h1M20 14h-1" />
      </svg>
      <span>QR code</span>
    </button>

    <a class="essay-tool share-btn" :href="xShareUrl" target="_blank" rel="noopener noreferrer">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M5 5l14 14M19 5 5 19" />
      </svg>
      <span>Share on X</span>
    </a>

    <button v-if="canShare" class="essay-tool share-btn" type="button" @click="nativeShare">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M12 15V4M8 7.5 12 4l4 3.5M6 12v6.5a1 1 0 0 0 1 1h10a1 1 0 0 0 1-1V12" />
      </svg>
      <span>Share…</span>
    </button>

    <span class="visually-hidden" role="status">{{ copied === 'copied' ? 'Link copied to clipboard' : '' }}</span>

    <div v-if="copied === 'failed'" class="share-fallback">
      <label for="share-fallback-url">Copy failed — select and copy the link manually:</label>
      <input id="share-fallback-url" ref="manualInput" class="share-fallback-input" type="text" readonly :value="url" @focus="$event.target.select()" />
    </div>

    <div v-if="qrOpen" class="qr-overlay" @click.self="closeQr" @keydown="onQrKeydown">
      <div ref="qrDialog" class="qr-dialog" role="dialog" aria-modal="true" aria-labelledby="qr-dialog-title">
        <div class="qr-dialog-head">
          <h2 id="qr-dialog-title">Scan to read</h2>
          <button ref="qrClose" class="qr-close" type="button" aria-label="Close QR code" @click="closeQr">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true">
              <path d="M6 6l12 12M18 6 6 18" />
            </svg>
          </button>
        </div>
        <div class="qr-frame">
          <img :src="qrSrc" :alt="`QR code linking to ${url}`" width="200" height="200" decoding="async" />
        </div>
        <p class="qr-url">{{ url }}</p>
      </div>
    </div>
  </div>
</template>
