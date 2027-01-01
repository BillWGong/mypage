<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { listenMedia, mediaQuery } from '../lib/media'
import { t } from '../lib/i18n'

const props = defineProps({
  toc: { type: Array, default: () => [] },
  language: { type: String, default: 'en' },
})

const route = useRoute()
const router = useRouter()

const open = ref(false)
const activeId = ref('')
const showTop = ref(false)
const desktop = ref(false)
const trigger = ref(null)
const panel = ref(null)

const hasToc = computed(() => props.toc.length > 0)
const labels = computed(() => ({
  contents: t(props.language, 'essay.contents'),
  close: t(props.language, 'essay.closeContents'),
  top: t(props.language, 'essay.backToTop'),
  aria: t(props.language, 'essay.tocAria'),
}))

let observer = null
let desktopMedia = null
let stopMedia = null
let scrollFrame = 0
let resizeFrame = 0
let scrollLocked = false
let offsets = []

function reducedMotion() {
  return typeof window !== 'undefined' && Boolean(window.matchMedia?.('(prefers-reduced-motion: reduce)').matches)
}

// Heading positions are measured once and cached; scrolling only reads
// window.scrollY and runs a binary search, never a DOM query.
function measure() {
  offsets = props.toc
    .map((item) => {
      const heading = document.getElementById(item.id)
      return heading ? { id: item.id, top: heading.getBoundingClientRect().top + window.scrollY } : null
    })
    .filter(Boolean)
}

function activeFromScroll() {
  const line = window.scrollY + 96
  let current = ''
  let low = 0
  let high = offsets.length - 1
  while (low <= high) {
    const mid = (low + high) >> 1
    if (offsets[mid].top <= line) {
      current = offsets[mid].id
      low = mid + 1
    } else {
      high = mid - 1
    }
  }
  return current
}

function syncActive() {
  const next = activeFromScroll()
  if (next !== activeId.value) activeId.value = next
}

// IntersectionObserver keeps the highlight in step while reading; the cached
// offsets cover jumps that skip across many sections at once.
function setupObserver() {
  observer?.disconnect()
  observer = null
  measure()
  if (typeof window === 'undefined' || !('IntersectionObserver' in window)) return
  const headings = props.toc.map((item) => document.getElementById(item.id)).filter(Boolean)
  if (!headings.length) return
  observer = new IntersectionObserver(
    (entries) => {
      const entered = entries
        .filter((entry) => entry.isIntersecting)
        .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)
      if (entered.length) activeId.value = entered[entered.length - 1].target.id
      else syncActive()
    },
    { rootMargin: '-96px 0px -64% 0px', threshold: 0 },
  )
  for (const heading of headings) observer.observe(heading)
  syncActive()
}

function onScroll() {
  if (scrollFrame) return
  scrollFrame = requestAnimationFrame(() => {
    scrollFrame = 0
    showTop.value = window.scrollY > 760
    syncActive()
  })
}

function onResize() {
  if (resizeFrame) return
  resizeFrame = requestAnimationFrame(() => {
    resizeFrame = 0
    measure()
    syncActive()
  })
}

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

function onDocumentPointer(event) {
  if (!desktop.value) return
  if (panel.value?.contains(event.target) || trigger.value?.contains(event.target)) return
  close(false)
}

function focusableItems() {
  if (!panel.value) return []
  return [...panel.value.querySelectorAll('a[href], button:not([disabled])')]
}

function onKeydown(event) {
  if (event.key === 'Escape') {
    event.preventDefault()
    close(true)
    return
  }
  if (event.key !== 'Tab' || desktop.value) return
  const items = focusableItems()
  if (!items.length) return
  const first = items[0]
  const last = items[items.length - 1]
  const active = document.activeElement
  if (event.shiftKey && (active === first || active === panel.value)) {
    event.preventDefault()
    last.focus()
  } else if (!event.shiftKey && active === last) {
    event.preventDefault()
    first.focus()
  }
}

function openPanel() {
  open.value = true
  if (!desktop.value) lockScroll()
  document.addEventListener('keydown', onKeydown)
  document.addEventListener('pointerdown', onDocumentPointer)
  nextTick(() => panel.value?.focus())
}

function close(restoreFocus = true) {
  if (!open.value) return
  open.value = false
  unlockScroll()
  document.removeEventListener('keydown', onKeydown)
  document.removeEventListener('pointerdown', onDocumentPointer)
  if (restoreFocus) nextTick(() => trigger.value?.focus())
}

function toggle() {
  if (open.value) close(true)
  else openPanel()
}

function scrollToTarget(target) {
  const top = target.getBoundingClientRect().top + window.scrollY - 28
  window.scrollTo({ top, behavior: reducedMotion() ? 'auto' : 'smooth' })
}

async function go(item, event) {
  if (event && (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0)) return
  event?.preventDefault()
  const target = document.getElementById(item.id)
  close(false)
  if (!target) return
  const hash = `#${item.id}`
  let currentHash = route.hash || ''
  try {
    currentHash = decodeURIComponent(currentHash)
  } catch {}
  if (currentHash === hash) {
    // Same section: scroll directly instead of a duplicate navigation.
    scrollToTarget(target)
  } else {
    await router.push({ path: route.path, hash })
  }
  activeId.value = item.id
  // Keep keyboard focus with the reader after jumping.
  target.setAttribute('tabindex', '-1')
  target.focus({ preventScroll: true })
}

async function backToTop(fromPanel = false) {
  if (fromPanel) close(false)
  if (route.hash) {
    await router.replace({ path: route.path, hash: '' })
    return
  }
  window.scrollTo({ top: 0, behavior: reducedMotion() ? 'auto' : 'smooth' })
}

onMounted(() => {
  desktopMedia = mediaQuery('(min-width: 1180px)')
  desktop.value = Boolean(desktopMedia.matches)
  stopMedia = listenMedia(desktopMedia, () => {
    desktop.value = Boolean(desktopMedia.matches)
    if (desktop.value) unlockScroll()
  })
  window.addEventListener('scroll', onScroll, { passive: true })
  window.addEventListener('resize', onResize)
  onScroll()
  setupObserver()
  document.fonts?.ready.then(() => {
    measure()
    syncActive()
  })
})

onBeforeUnmount(() => {
  observer?.disconnect()
  stopMedia?.()
  window.removeEventListener('scroll', onScroll)
  window.removeEventListener('resize', onResize)
  if (scrollFrame) cancelAnimationFrame(scrollFrame)
  if (resizeFrame) cancelAnimationFrame(resizeFrame)
  unlockScroll()
  document.removeEventListener('keydown', onKeydown)
  document.removeEventListener('pointerdown', onDocumentPointer)
})

watch(
  () => props.toc,
  () => {
    close(false)
    nextTick(setupObserver)
  },
)
</script>

<template>
  <div v-if="hasToc" class="essay-toc">
    <button
      ref="trigger"
      class="toc-trigger"
      :class="{ 'is-desktop': desktop }"
      type="button"
      :aria-label="desktop ? undefined : labels.contents"
      :aria-expanded="open ? 'true' : 'false'"
      aria-controls="essay-toc-panel"
      @click="toggle"
    >
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true">
        <path d="M5 7h14M5 12h14M5 17h9" />
      </svg>
      <span v-if="desktop" class="toc-trigger-text">{{ labels.contents }}</span>
    </button>

    <button
      class="toc-top"
      :class="{ 'is-visible': showTop, 'is-desktop': desktop }"
      type="button"
      :aria-label="labels.top"
      :tabindex="desktop || !showTop ? -1 : 0"
      :aria-hidden="desktop || !showTop ? 'true' : undefined"
      @click="backToTop(false)"
    >
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M12 19V5M6.5 10.5 12 5l5.5 5.5" />
      </svg>
    </button>

    <div v-if="open && !desktop" class="toc-backdrop" @click="close(true)"></div>

    <div
      v-if="open"
      id="essay-toc-panel"
      ref="panel"
      class="toc-panel"
      :class="{ 'is-desktop': desktop }"
      role="dialog"
      :aria-modal="desktop ? undefined : 'true'"
      :aria-label="labels.aria"
      tabindex="-1"
    >
      <div class="toc-panel-head">
        <span class="toc-panel-title">{{ labels.contents }}</span>
        <button class="toc-close" type="button" :aria-label="labels.close" @click="close(true)">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true">
            <path d="M6 6l12 12M18 6 6 18" />
          </svg>
        </button>
      </div>
      <nav :aria-label="labels.aria">
        <ol class="toc-list">
          <li
            v-for="item in toc"
            :key="item.id"
            class="toc-item"
            :class="[`toc-level-${item.level}`, { 'is-active': activeId === item.id }]"
          >
            <a
              :href="`#${item.id}`"
              :aria-current="activeId === item.id ? 'location' : undefined"
              @click="go(item, $event)"
            >{{ item.text }}</a>
          </li>
        </ol>
      </nav>
      <button class="toc-panel-top" type="button" @click="backToTop(true)">{{ labels.top }} ↑</button>
    </div>
  </div>
</template>
