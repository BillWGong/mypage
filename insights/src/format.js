import { locale } from './i18n'

function intlLocale() {
  return locale.value === 'zh' ? 'zh-CN' : 'en-US'
}

export function formatNumber(value) {
  return new Intl.NumberFormat(intlLocale()).format(Number(value) || 0)
}

export function formatDateTime(unixSeconds) {
  if (!unixSeconds) return '—'
  return new Intl.DateTimeFormat(intlLocale(), {
    year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false,
  }).format(new Date(unixSeconds * 1000))
}

export function formatDate(unixSeconds) {
  if (!unixSeconds) return '—'
  return new Intl.DateTimeFormat(intlLocale(), { year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(unixSeconds * 1000))
}

export function formatBytes(bytes) {
  const value = Number(bytes) || 0
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`
  if (value < 1024 * 1024 * 1024) return `${(value / 1024 / 1024).toFixed(1)} MB`
  return `${(value / 1024 / 1024 / 1024).toFixed(2)} GB`
}

export function formatDuration(totalSeconds) {
  const seconds = Math.max(0, Number(totalSeconds) || 0)
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const minutes = Math.floor((seconds % 3600) / 60)
  if (locale.value === 'zh') {
    if (days > 0) return `${days} 天 ${hours} 小时`
    if (hours > 0) return `${hours} 小时 ${minutes} 分`
    return `${minutes} 分 ${seconds % 60} 秒`
  }
  if (days > 0) return `${days}d ${hours}h`
  if (hours > 0) return `${hours}h ${minutes}m`
  return `${minutes}m ${seconds % 60}s`
}

export function isoDay(date = new Date()) {
  const y = date.getFullYear()
  const m = String(date.getMonth() + 1).padStart(2, '0')
  const d = String(date.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

export function daysAgoISO(days) {
  const date = new Date()
  date.setDate(date.getDate() - (days - 1))
  return isoDay(date)
}

export function channelLabel(channel) {
  return `analytics.channel.${channel || 'direct'}`
}

export function languageLabel(language) {
  return `analytics.lang.${language || 'en'}`
}
