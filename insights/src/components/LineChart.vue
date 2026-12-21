<script setup>
import { computed } from 'vue'
import { t } from '../i18n'
import { formatNumber } from '../format'

const props = defineProps({
  series: { type: Array, default: () => [] },
  // Optional custom keys; defaults to PV/UV points.
  showUv: { type: Boolean, default: true },
})

const W = 660
const H = 220
const PAD = { left: 48, right: 16, top: 14, bottom: 30 }

const data = computed(() => props.series || [])
const maxValue = computed(() => {
  let max = 0
  for (const point of data.value) {
    max = Math.max(max, Number(point.pv) || 0, props.showUv ? Number(point.uv) || 0 : 0, Number(point.en) || 0, Number(point.zh) || 0)
  }
  return Math.max(1, max)
})

function x(index) {
  const count = data.value.length
  if (count <= 1) return PAD.left + (W - PAD.left - PAD.right) / 2
  return PAD.left + (index / (count - 1)) * (W - PAD.left - PAD.right)
}

function y(value) {
  return PAD.top + (1 - (Number(value) || 0) / maxValue.value) * (H - PAD.top - PAD.bottom)
}

function linePath(pick) {
  return data.value
    .map((point, index) => `${index === 0 ? 'M' : 'L'}${x(index).toFixed(1)},${y(pick(point)).toFixed(1)}`)
    .join(' ')
}

const pvPath = computed(() => linePath((point) => point.pv ?? 0))
const uvPath = computed(() => linePath((point) => point.uv ?? 0))
const enPath = computed(() => linePath((point) => point.en ?? 0))
const zhPath = computed(() => linePath((point) => point.zh ?? 0))

const gridLines = computed(() => {
  const lines = []
  for (let i = 0; i <= 4; i++) {
    const value = (maxValue.value / 4) * i
    lines.push({ y: y(value), label: formatNumber(Math.round(value)) })
  }
  return lines
})

const xLabels = computed(() => {
  const points = data.value
  if (!points.length) return []
  const indices = points.length <= 2 ? points.map((_, i) => i) : [0, Math.floor((points.length - 1) / 2), points.length - 1]
  return [...new Set(indices)].map((index) => ({
    x: x(index),
    label: String(points[index].day || '').slice(5),
    anchor: index === 0 ? 'start' : index === points.length - 1 ? 'end' : 'middle',
  }))
})

const lastPoint = computed(() => data.value[data.value.length - 1] || null)
</script>

<template>
  <div class="chart-wrap">
    <svg class="chart" :viewBox="`0 0 ${W} ${H}`" role="img" :aria-label="t('overview.trend')">
      <g v-for="line in gridLines" :key="line.y">
        <line class="chart-grid" :x1="PAD.left" :x2="W - PAD.right" :y1="line.y" :y2="line.y" />
        <text class="chart-axis" :x="PAD.left - 8" :y="line.y + 4" text-anchor="end">{{ line.label }}</text>
      </g>
      <text v-for="label in xLabels" :key="label.label + label.x" class="chart-axis" :x="label.x" :y="H - 8" :text-anchor="label.anchor">{{ label.label }}</text>
      <path class="chart-line chart-line-pv" :d="pvPath" />
      <path v-if="showUv" class="chart-line chart-line-uv" :d="uvPath" />
      <template v-if="!showUv && lastPoint">
        <path class="chart-line chart-line-en" :d="enPath" />
        <path class="chart-line chart-line-zh" :d="zhPath" />
      </template>
    </svg>
    <div class="chart-legend">
      <span><i class="legend-swatch swatch-pv"></i>{{ t('common.pv') }}</span>
      <span v-if="showUv"><i class="legend-swatch swatch-uv"></i>{{ t('common.uv') }}</span>
      <template v-if="!showUv">
        <span><i class="legend-swatch swatch-en"></i>{{ t('analytics.en') }}</span>
        <span><i class="legend-swatch swatch-zh"></i>{{ t('analytics.zh') }}</span>
      </template>
    </div>
  </div>
</template>
