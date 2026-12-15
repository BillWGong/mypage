<script setup>
import { onMounted, onUnmounted, ref } from 'vue'
import PageIcon from './PageIcon.vue'
// Precomputed with @tomagranate/liquid-glass 0.0.2 generateDisplacementMap
// (36 x 32, radius 16, depth 11, DPR 3). See public/licenses.
import displacement from './lens.png?inline'

const choices = [
  { value: 'light', icon: 'sun', label: 'Light theme' },
  { value: 'dark', icon: 'moon', label: 'Dark theme' },
  { value: 'system', icon: 'system', label: 'Use system theme' },
]
const selected = ref(2)
const position = ref(2)
const pressed = ref(false)
const stretch = ref(0)
let media, motion, root, gesture, frame, suppressClick = false
let darkness = 0
const clamp = x => Math.max(0, Math.min(1,x))
const tone = index => index === 2 ? Number(media.matches) : index
const toneAt = x => x <= 1 ? x : 1 + (tone(2)-1)*(x-1)

function applyTheme() {
  const dark = tone(selected.value)
  root.dataset.theme = dark ? 'dark' : 'light'
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content',dark ? '#171816' : '#fbfaf8')
}
function paint(x, shade) {
  position.value = x
  darkness = clamp(shade)
  root.style.setProperty('--shade',darkness*100+'%')
  root.classList.add('mixing')
}
function finish() {
  cancelAnimationFrame(frame)
  position.value = selected.value
  darkness = tone(selected.value)
  stretch.value = 0
  applyTheme()
  root.classList.remove('mixing')
  root.style.removeProperty('--shade')
}
function settle(index, save = true) {
  cancelAnimationFrame(frame)
  selected.value = index
  if (save) {
    try { localStorage.setItem('billw-theme',choices[index].value) } catch {}
  }
  const from = position.value, startTone = darkness, endTone = tone(index)
  if (motion.matches || (from === index && startTone === endTone)) return finish()
  const start = performance.now()
  function tick(time) {
    const t = clamp((time-start)/420)
    if (t === 1) return finish()
    // Damped travel and a bounded colour curve share the same clock.
    const travel = 1 - Math.exp(-7*t)*(Math.cos(6*t)+.82*Math.sin(6*t))
    stretch.value = Math.min(1,Math.abs(from-index))*Math.sin(Math.PI*Math.min(1,t*2))
    paint(from+(index-from)*travel,startTone+(endTone-startTone)*clamp(travel))
    frame = requestAnimationFrame(tick)
  }
  frame = requestAnimationFrame(tick)
}
function down(e,index) {
  if (!e.isPrimary || e.button !== 0 || gesture) return
  suppressClick = false
  const box = e.currentTarget.getBoundingClientRect()
  gesture = { id:e.pointerId, start:e.clientX, center:box.left+box.width/2,
    width:box.width, index, origin:position.value, moved:false }
  e.currentTarget.setPointerCapture(e.pointerId)
  pressed.value = true
}
function move(e) {
  const g = gesture
  if (!g || e.pointerId !== g.id) return
  const delta = e.clientX-g.start
  if (!g.moved && Math.abs(delta)<3) return
  g.moved = true
  cancelAnimationFrame(frame)
  const raw = g.index === selected.value ? g.origin+delta/g.width : g.index+(e.clientX-g.center)/g.width
  const x = clamp(raw/2)*2
  stretch.value = Math.sin(Math.PI*(x%1))
  paint(x,motion.matches ? tone(Math.round(x)) : toneAt(x))
}
function release(e, cancelled = false) {
  if (!gesture || gesture.id !== e.pointerId) return
  const moved = gesture.moved
  gesture = null
  pressed.value = false
  suppressClick = moved || cancelled
  if (moved) settle(cancelled ? selected.value : Math.round(position.value),!cancelled)
}
function click(e,index) {
  if (!suppressClick || e.detail === 0) settle(index)
  suppressClick = false
}
function systemChanged() {
  if (!gesture && selected.value === 2) settle(2,false)
}
onMounted(() => {
  root = document.documentElement
  media = window.matchMedia('(prefers-color-scheme: dark)')
  motion = window.matchMedia('(prefers-reduced-motion: reduce)')
  try {
    const value = localStorage.getItem('billw-theme')
    const index = choices.findIndex(choice => choice.value === value)
    if (index >= 0) selected.value = index
  } catch {}
  media.addEventListener('change',systemChanged)
  finish()
})
onUnmounted(() => {
  media.removeEventListener('change',systemChanged)
  finish()
})
</script>

<template>
  <div class="theme-switcher" :class="{ pressed }" role="group" aria-label="Color theme"
    :style="{ '--offset': position*36+'px', '--stretch':stretch, '--glint': 15+position*35+'%' }">
    <button v-for="(choice,i) in choices" :key="choice.value" type="button" :aria-label="choice.label"
      :title="choice.label" :aria-pressed="selected===i"
      @pointerdown="down($event,i)" @pointermove="move" @pointerup="release($event)"
      @pointercancel="release($event,true)" @lostpointercapture="release($event,true)" @click="click($event,i)">
      <PageIcon :name="choice.icon" />
    </button>
    <svg class="lens-defs" aria-hidden="true" width="0" height="0">
      <defs>
        <filter id="theme-refraction" x="0" y="0" width="100%" height="100%" color-interpolation-filters="sRGB">
          <feImage :href="displacement" preserveAspectRatio="none" width="100%" height="100%" result="map" />
          <feDisplacementMap in="SourceGraphic" in2="map" scale="-9" xChannelSelector="R" yChannelSelector="G"/>
        </filter>
      </defs>
    </svg>
    <span class="lens" aria-hidden="true">
      <span class="optics">
        <span class="reflection">
          <PageIcon v-for="choice in choices" :key="choice.value" :name="choice.icon"/>
        </span>
      </span>
    </span>
  </div>
</template>
