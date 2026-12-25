<script setup>
import { computed, ref } from 'vue'

const props = defineProps({
  language: { type: String, default: 'en' },
})

const copy = {
  en: {
    group: 'Activity ring interaction demo',
    place: 'Xiaomi Smart Band 10 Pro',
    kindWidget: 'Activity rings',
    kindDetail: 'Details',
    today: 'Today',
    statusWidget: ['Activity on', 'the widget'],
    statusDetail: ['Up to date', 'in Details'],
    statusBack: ['Back to the', 'old reading'],
    widgetLabel: 'Open activity ring details',
    detailLabel: 'Back to activity rings widget',
    seeDetails: 'See details',
    goBack: 'Go back',
    note: ['Illustration only. The rings show example data.'],
  },
  zh: {
    group: '运动环交互演示',
    place: '小米手环 10 Pro',
    kindWidget: '运动环',
    kindDetail: '运动详情',
    today: '今天',
    statusWidget: ['小组件里的', '运动进度'],
    statusDetail: ['详情页已经', '有新数据'],
    statusBack: ['退回来，还是', '原来的进度'],
    widgetLabel: '点开运动环，查看详情',
    detailLabel: '退回运动环小组件',
    seeDetails: '点进详情',
    goBack: '退回小组件',
    note: ['交互示意，非实机截图', '环形进度为举例'],
  },
}

const detail = ref(false)
const seen = ref(false)
const t = computed(() => copy[props.language] ?? copy.en)

const statusLines = computed(() => {
  if (detail.value) return t.value.statusDetail
  if (seen.value) return t.value.statusBack
  return t.value.statusWidget
})

function toggle() {
  seen.value = true
  detail.value = !detail.value
}
</script>

<template>
  <figure class="ring-demo" :class="{ 'show-full': detail }" role="group" :aria-label="t.group">
    <div class="stage">
      <button
        class="watch"
        type="button"
        :aria-label="detail ? t.detailLabel : t.widgetLabel"
        :aria-expanded="detail"
        @click="toggle"
      >
        <span class="face">
          <span class="kind">{{ detail ? t.kindDetail : t.kindWidget }}</span>
          <svg class="dial" viewBox="0 0 116 116" fill="none" stroke-width="12" aria-hidden="true" stroke-linecap="round">
            <g opacity=".22">
              <circle cx="58" cy="58" r="50" stroke="#ff744f" />
              <circle cx="58" cy="58" r="35" stroke="#c3fa56" />
              <circle cx="58" cy="58" r="20" stroke="#49dcf0" />
            </g>
            <circle class="arc r1" cx="58" cy="58" r="50" stroke="#ff744f" pathLength="100" />
            <circle class="arc r2" cx="58" cy="58" r="35" stroke="#c3fa56" pathLength="100" />
            <circle class="arc r3" cx="58" cy="58" r="20" stroke="#49dcf0" pathLength="100" />
          </svg>
          <span>{{ t.today }}</span>
        </span>
      </button>

      <div class="words">
        <div class="place">{{ t.place }}</div>
        <div class="status" role="status" aria-live="polite">
          <span v-for="line in statusLines" :key="line" class="status-line">{{ line }}</span>
        </div>
        <button class="toggle" type="button" :aria-expanded="detail" @click="toggle">
          <span>{{ detail ? t.goBack : t.seeDetails }}</span>
          <svg class="arrow" :class="{ reversed: detail }" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
            <path d="M1 8h13m-6-6 6 6-6 6" />
          </svg>
        </button>
        <div class="note">
          <span v-for="line in t.note" :key="line" class="note-line">{{ line }}</span>
        </div>
      </div>
    </div>
  </figure>
</template>

<style scoped>
.ring-demo {
  container-type: inline-size;
  isolation: isolate;
  width: 100%;
  max-width: 38rem;
  margin: 1.7rem auto 0;
  color: var(--text);
  font-family: system-ui, 'PingFang SC', sans-serif;
  font-size: 16px;
  line-height: 1.5;
}

.stage {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: clamp(25px, 10cqw, 100px);
  min-height: 320px;
  padding-inline: 18px;
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: 4px;
  background:
    radial-gradient(circle, var(--line) 0.78px, transparent 1px) 0 0 / 13px 13px,
    var(--surface);
}

.ring-demo button {
  appearance: none;
  -webkit-appearance: none;
  font-family: inherit;
  cursor: pointer;
  touch-action: manipulation;
}

.watch {
  position: relative;
  z-index: 1;
  flex: none;
  width: 166px;
  height: 222px;
  padding: 4px;
  border: 1px solid #656664;
  border-radius: 41px;
  background: linear-gradient(135deg, #969c97, #dddcd5 13%, #edeae4 38%, #b2afa9 65%, #726e66 94%);
  box-shadow: 0 6px 6px #11251f38, 0 18px 28px #122d2733, inset 0 1px 2px #fff8;
  color: #f4f8f6;
}

.watch::before,
.watch::after {
  content: '';
  position: absolute;
  left: 26px;
  right: 26px;
  z-index: -1;
  height: 90px;
  background: linear-gradient(90deg, #2d3c39, #51625d 2%, #273735 6%, #2d403b 42%, #273736 95%, #17221f 99%);
  box-shadow: 4px 0 10px #11221d38;
}

.watch::before { bottom: 99.95%; border-radius: 0 0 7px 7px; }
.watch::after { top: 99.95%; border-radius: 7px 7px 0 0; }

.face {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 9px;
  height: 100%;
  border-radius: 37px;
  background: linear-gradient(140deg, #222628, #080909 40%, #030404);
  box-shadow: inset 0 2px 2px #000, inset 0 0 2px #fff6;
}

.face span {
  display: block;
  font-size: 13px;
  font-weight: 500;
  line-height: 1.25;
  letter-spacing: .04em;
}

.dial {
  display: block;
  width: 112px;
  height: 112px;
  transform: rotate(-90deg);
}

.arc { transition: stroke-dasharray .48s cubic-bezier(.17, .65, .3, 1); }
.r1 { stroke-dasharray: 33 100; }
.r2 { stroke-dasharray: 14 100; }
.r3 { stroke-dasharray: 23 100; }
.ring-demo.show-full .r1 { stroke-dasharray: 87 100; }
.ring-demo.show-full .r2 { stroke-dasharray: 75 100; }
.ring-demo.show-full .r3 { stroke-dasharray: 68 100; }

.words {
  display: flex;
  flex: 0 1 198px;
  flex-direction: column;
  align-items: flex-start;
  gap: 10px;
  padding: 20px 0;
}

.place {
  color: var(--accent);
  font-size: 12px;
  font-weight: 600;
  line-height: 1.5;
  letter-spacing: .08em;
}

.status {
  min-height: 2.72em;
  font-size: clamp(20px, 4cqw, 25px);
  font-weight: 650;
  line-height: 1.36;
  letter-spacing: -.03em;
}

.status-line,
.note-line { display: block; }

.toggle {
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 44px;
  margin: 3px 0;
  padding: 8px 19px;
  border: 0;
  border-radius: 24px;
  background: var(--text);
  color: var(--surface);
  font-size: 14px;
  line-height: 1.3;
}

.toggle:hover { opacity: .86; }
.toggle svg { transition: transform 180ms ease; }
.toggle .arrow.reversed { transform: rotate(180deg); }

.note {
  color: var(--muted);
  font-size: 12px;
  line-height: 1.6;
}

@container (max-width: 430px) {
  .stage { gap: 14px; min-height: 265px; padding: 0 10px; }
  .watch { width: 129px; height: 176px; padding: 3px; border-radius: 32px; }
  .face { gap: 6px; border-radius: 29px; }
  .dial { width: 88px; height: 88px; }
  .face span { font-size: 12px; }
  .watch::before, .watch::after { left: 19px; right: 19px; }
  .status { font-size: 18px; }
  .toggle { gap: 6px; padding: 8px 14px; font-size: 13px; }
  .words { flex-basis: 139px; }
}

@media (prefers-reduced-motion: reduce) {
  .arc, .toggle svg { transition: none; }
}
</style>
