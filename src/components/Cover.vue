<script>
// Keep this only for the current document. A reload starts a fresh intro.
let introComplete = false
</script>

<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { mediaQuery, listenMedia } from '../lib/media'
import { routeLanguage, t } from '../lib/i18n'
import Signature from './Signature.vue'
import ThemeSwitcher from './ThemeSwitcher.vue'

const route = useRoute()
const lang = computed(() => routeLanguage(route))
const guestbookPath = computed(() => (lang.value === 'zh' ? '/guestbook/zh' : '/guestbook'))

const cover = ref(null)
const stage = ref(null)
const mark = ref(null)
let frame, media, stopMedia, distance, dx, dy, scale, last
const alreadySeen = introComplete
let settled = alreadySeen

function settle() {
  // Drop the intro scroll range without shifting the content in the viewport.
  const main = document.getElementById('main')
  const before = main.getBoundingClientRect().top
  settled = true
  introComplete = true
  window.removeEventListener('scroll', schedule)
  cover.value.classList.add('is-settled')
  mark.value.style.removeProperty('transform')
  const delta = main.getBoundingClientRect().top - before
  if (delta) window.scrollBy({ top: delta, behavior: 'instant' })
}

function measure(){
  if (settled) return
  const box = stage.value
  if (!box) return
  distance = Math.max(1,cover.value.offsetHeight-box.offsetHeight)
  dx = -Math.min(box.clientWidth,704)/2+26
  dy = 51-box.clientHeight/2
  scale = 52/mark.value.offsetWidth
  last = null
  cancelAnimationFrame(frame)
  render()
}
function render(){
  frame = 0
  const el = stage.value
  if (!el || settled || media.matches) return
  const offset = -cover.value.getBoundingClientRect().top
  // Allow for subpixel rounding when scrollIntoView lands on the main section.
  if (offset >= distance - 1) return settle()
  const p = Math.max(0,offset/distance)
  if(last === p) return
  last = p
  const k = 1-(1-p)**2.6
  mark.value.style.transform = 'translate3d('+dx*k+'px,'+dy*k+'px,0) scale('+(1+(scale-1)*k)+')'
  el.style.setProperty('--fade',Math.max(0,1-p*1.65))
  el.querySelector('.enter').inert = p>.58
}
function schedule(){ if(!frame) frame=requestAnimationFrame(render) }
function jump(e,href){
  if(!href.startsWith('#') || e.metaKey || e.ctrlKey || e.shiftKey) return
  const target=document.querySelector(href)
  if(!target) return
  e.preventDefault()
  target.setAttribute('tabindex','-1')
  target.focus({preventScroll:true})
  target.scrollIntoView({block:'start'})
}
onMounted(()=>{
  if (alreadySeen) return
  media=mediaQuery('(prefers-reduced-motion: reduce), (max-height:359px)')
  stopMedia = listenMedia(media, measure)
  window.addEventListener('resize',measure)
  window.addEventListener('scroll',schedule,{passive:true})
  measure()
})
onUnmounted(()=>{
  cancelAnimationFrame(frame)
  stopMedia?.()
  window.removeEventListener('resize',measure)
  window.removeEventListener('scroll',schedule)
})
</script>

<template>
  <div ref="cover" class="cover" :class="{ 'is-settled': alreadySeen }">
    <header ref="stage" class="stage">
      <div class="bar">
        <nav class="site-nav" aria-label="Primary">
          <RouterLink to="/essays">Essays</RouterLink>
          <RouterLink :to="guestbookPath">{{ t(lang, 'nav.guestbook') }}</RouterLink>
        </nav>
        <ThemeSwitcher />
      </div>
      <a ref="mark" class="signature" href="#main" aria-label="BillW Gong — about" @click="jump($event,'#main')"><Signature /></a>
      <a class="enter" href="#main" @click="jump($event,'#main')">About BillW <span>↓</span></a>
    </header>
  </div>
</template>
