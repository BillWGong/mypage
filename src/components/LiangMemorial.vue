<script setup>
import { nextTick, onMounted, onUnmounted, ref } from 'vue'

const expiresAt = Date.parse('2026-12-25T00:00:00+08:00')
const sessionKey = 'billw:liang-memorial-seen'
const fundraiser = 'https://www.gofundme.com/f/help-liang-jiecais-family-after-the-brutal-brooklyn-subway'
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
  <section v-if="visible" class="memorial" lang="zh-CN" aria-labelledby="liang-title">
    <p class="memorial-kicker" lang="en">In memoriam</p>
    <h2 id="liang-title">悼念梁杰财</h2>
    <p>梁杰财生前是一名厨师，在纽约布鲁克林地铁遇袭后，于 2026 年 12 月 4 日离世。谨致哀思，愿他的家人得到关怀与支持。</p>
    <div class="memorial-actions">
      <button type="button" class="memorial-button" @click="openMemorial">打开纪念弹窗</button>
      <a :href="fundraiser">前往 GoFundMe 捐款 ↗</a>
    </div>

    <dialog ref="dialog" class="memorial-dialog" aria-labelledby="liang-dialog-title" aria-describedby="liang-dialog-description">
      <p class="memorial-kicker" lang="en">In memory of Jacky Liang</p>
      <h2 id="liang-dialog-title">为梁杰财默哀</h2>
      <p id="liang-dialog-description">愿我们停留片刻，记住梁杰财，并向他的家人致以慰问。</p>
      <p>如愿提供帮助，可前往其亲属 Jiming Wu 发起的 GoFundMe 筹款页面，了解善款如何支持家人的出行与生活。</p>
      <div class="memorial-actions">
        <a :href="fundraiser">前往 GoFundMe 捐款 ↗</a>
        <a :href="report">查看相关报道 ↗</a>
      </div>
      <form method="dialog">
        <button class="memorial-button" autofocus>关闭</button>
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
