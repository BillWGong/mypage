<script setup>
import { nextTick, onMounted, onUnmounted, ref } from 'vue'
import memorialPhoto from './liang-memorial.jpg'

const expiresAt = Date.parse('2026-12-25T00:00:00+08:00')
const sessionKey = 'billw:liang-memorial-seen'
const fundraiser = 'https://www.gofundme.com/f/help-liang-jiecais-family-after-the-brutal-brooklyn-subway'
const photoSource = 'https://kstationtv.com/2026/12/10/news-from-jackson-wang-to-ningning-asian-artists-and-k-pop-stars-speak-out-after-the-death-of-jacky-liang-in-new-york/?lang=en'
const report = 'https://www.thepaper.cn/newsDetail_forward_34669748'
const visible = ref(Date.now() < expiresAt)
const dialog = ref(null)
let expiryTimer

function checkExpiry() {
  clearTimeout(expiryTimer)
  const remaining = expiresAt - Date.now()
  if (remaining <= 0) {
    dialog.value?.close()
    visible.value = false
    return
  }
  expiryTimer = setTimeout(checkExpiry, Math.min(remaining, 2_147_483_647))
}

function openMemorial() {
  checkExpiry()
  if (visible.value && dialog.value && !dialog.value.open) dialog.value.showModal()
}

onMounted(async () => {
  checkExpiry()
  document.addEventListener('visibilitychange', checkExpiry)
  if (!visible.value) return
  try {
    if (sessionStorage.getItem(sessionKey)) return
  } catch {}
  await nextTick()
  openMemorial()
  if (dialog.value?.open) {
    try { sessionStorage.setItem(sessionKey, '1') } catch {}
  }
})

onUnmounted(() => {
  clearTimeout(expiryTimer)
  document.removeEventListener('visibilitychange', checkExpiry)
})
</script>

<template>
  <section v-if="visible" class="memorial" lang="en" aria-labelledby="liang-title">
    <p class="memorial-kicker" lang="en">In memoriam</p>
    <h2 id="liang-title">Remembering Jacky Liang</h2>
    <p>Jacky Liang (Liang Jie Cai) was a chef who died on December 4, 2026, after an attack on the subway in Brooklyn. We remember him and extend our condolences to his family.</p>
    <a class="memorial-photo" :href="photoSource" aria-label="Memorial image source: Kstation TV">
      <img :src="memorialPhoto" width="428" height="467" alt="Black-and-white memorial portrait of Jacky Liang">
    </a>
    <div class="memorial-actions">
      <button type="button" class="memorial-button" @click="openMemorial">Open memorial</button>
      <a :href="fundraiser">Donate on GoFundMe ↗</a>
    </div>

    <dialog ref="dialog" class="memorial-dialog" aria-labelledby="liang-dialog-title" aria-describedby="liang-dialog-description">
      <p class="memorial-kicker" lang="en">In memory of Jacky Liang</p>
      <h2 id="liang-dialog-title">A moment of silence for Jacky Liang</h2>
      <a class="memorial-photo" :href="photoSource" aria-label="Memorial image source: Kstation TV">
        <img :src="memorialPhoto" width="428" height="467" alt="Black-and-white memorial portrait of Jacky Liang">
      </a>
      <p id="liang-dialog-description">Please take a moment to remember Jacky Liang and keep his family in your thoughts.</p>
      <p>If you’d like to help, his cousin Jiming Wu’s GoFundMe explains how donations support the family’s travel and living expenses.</p>
      <div class="memorial-actions">
        <a :href="fundraiser">Donate on GoFundMe ↗</a>
        <a :href="report">Read the coverage (Chinese) ↗</a>
      </div>
      <form method="dialog">
        <button class="memorial-button" autofocus>Close</button>
      </form>
    </dialog>
  </section>
</template>

<style scoped>
.memorial, .memorial-dialog {
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 6px;
  color: var(--body);
  padding: clamp(16px, 4vw, 24px);
  font-size: 16px;
}

.memorial { margin-top: 26px; }
.memorial h2 { color: var(--text); font-size: 23px; font-style: normal; font-weight: 600; }
.memorial-kicker { color: var(--muted); font-size: 13px; font-style: italic; }
.memorial h2 + p, .memorial-dialog p + p { margin-top: .55em; }
.memorial-photo { display: block; width: fit-content; margin: 12px 0; }
.memorial-photo img { display: block; width: auto; height: min(220px, 28vh); max-width: 100%; object-fit: contain; border-radius: 4px; }
.memorial-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 10px 20px; margin-top: 14px; }
.memorial-actions a { text-decoration-color: currentColor; }

.memorial-button {
  background: var(--background);
  border: 1px solid var(--line);
  border-radius: 4px;
  color: var(--text);
  cursor: pointer;
  padding: 5px 12px;
}

.memorial-dialog {
  width: min(440px, calc(100% - 32px));
  max-height: calc(100% - 32px);
}

.memorial-dialog::backdrop { background: rgb(0 0 0 / 60%); }
.memorial-dialog form { display: flex; justify-content: flex-end; margin-top: 18px; }
</style>
