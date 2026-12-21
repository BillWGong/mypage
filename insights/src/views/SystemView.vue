<script setup>
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, auth } from '../api'
import { t } from '../i18n'
import { formatBytes, formatDateTime, formatDuration, formatNumber } from '../format'

const router = useRouter()
const data = ref(null)
const loading = ref(true)
const error = ref(false)
const actionError = ref('')
const busy = ref(false)

const knownEvents = ['login_failed', 'turnstile_failed', 'like_anomaly']

function eventLabel(kind) {
  return knownEvents.includes(kind) ? t(`event.${kind}`) : kind
}

function modeLabel(mode) {
  return { live: 'system.modeLive', test: 'system.modeTest', disabled: 'system.modeDisabled' }[mode] || mode
}

function eventEntries(map) {
  return Object.entries(map || {}).sort((a, b) => b[1] - a[1])
}

async function load() {
  loading.value = true
  error.value = false
  try {
    data.value = await api('/api/system')
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

async function toggleSetting(key) {
  if (!data.value || busy.value) return
  busy.value = true
  actionError.value = ''
  const payload = key === 'commentsEnabled'
    ? { commentsEnabled: !data.value.settings.commentsEnabled }
    : { guestbookEnabled: !data.value.settings.guestbookEnabled }
  try {
    await api('/api/settings', { method: 'PATCH', body: payload })
    await load()
  } catch {
    actionError.value = t('common.error')
  } finally {
    busy.value = false
  }
}

async function signOutAll() {
  if (busy.value) return
  busy.value = true
  try {
    await api('/api/auth/logout-all', { method: 'POST' })
  } catch {}
  auth.user = null
  busy.value = false
  router.replace({ name: 'login' })
}

onMounted(load)
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">System</p>
        <h1>{{ t('system.title') }}</h1>
      </div>
      <div class="head-actions">
        <button class="btn" type="button" @click="load">{{ t('common.refresh') }}</button>
        <button class="btn btn-danger" type="button" :disabled="busy" @click="signOutAll">{{ t('auth.logoutAll') }}</button>
      </div>
    </div>

    <p v-if="actionError" class="form-error" role="alert">{{ actionError }}</p>
    <p v-if="loading" class="state-box">{{ t('common.loading') }}</p>
    <div v-else-if="error" class="state-box">
      <p>{{ t('common.error') }}</p>
      <button class="btn" type="button" @click="load">{{ t('common.retry') }}</button>
    </div>
    <template v-else-if="data">
      <div class="system-grid">
        <section class="panel">
          <h2>{{ t('system.service') }}</h2>
          <dl class="kv">
            <dt>{{ t('system.version') }}</dt><dd>{{ data.service.version || '—' }}</dd>
            <dt>{{ t('system.commit') }}</dt><dd><code class="mono">{{ data.service.commit }}</code></dd>
            <dt>{{ t('system.goVersion') }}</dt><dd>{{ data.service.goVersion }}</dd>
            <dt>{{ t('system.env') }}</dt><dd>{{ data.service.env }}</dd>
            <dt>{{ t('system.startedAt') }}</dt><dd>{{ formatDateTime(data.service.startedAt) }}</dd>
            <dt>{{ t('system.uptime') }}</dt><dd>{{ formatDuration(data.service.uptime) }}</dd>
          </dl>
        </section>

        <section class="panel">
          <h2>{{ t('system.database') }}</h2>
          <dl class="kv">
            <dt>{{ t('system.schemaVersion') }}</dt><dd>{{ data.database.schemaVersion }}</dd>
            <dt>{{ t('system.journalMode') }}</dt><dd>{{ data.database.journalMode }}</dd>
            <dt>{{ t('system.size') }}</dt><dd>{{ formatBytes(data.database.sizeBytes) }}</dd>
            <dt>{{ t('system.walSize') }}</dt><dd>{{ formatBytes(data.database.walBytes) }}</dd>
            <dt>{{ t('system.quickCheck') }}</dt><dd><span class="badge" :class="data.database.quickCheck === 'ok' ? 'badge-published' : 'badge-rejected'">{{ data.database.quickCheck }}</span></dd>
            <dt>{{ t('system.pageViews') }}</dt><dd>{{ formatNumber(data.database.counts.pageViews) }}</dd>
            <dt>{{ t('system.visitors') }}</dt><dd>{{ formatNumber(data.database.counts.visitors) }}</dd>
            <dt>{{ t('common.likes') }}</dt><dd>{{ formatNumber(data.database.counts.likes) }}</dd>
            <dt>{{ t('common.comments') }}</dt><dd>{{ formatNumber(data.database.counts.comments) }}</dd>
            <dt>{{ t('scope.guestbook') }}</dt><dd>{{ formatNumber(data.database.counts.guestbook) }}</dd>
            <dt>{{ t('system.articles') }}</dt><dd>{{ formatNumber(data.database.counts.articles) }}</dd>
          </dl>
        </section>

        <section class="panel">
          <h2>{{ t('system.backup') }}</h2>
          <dl class="kv">
            <dt>{{ t('system.lastBackup') }}</dt>
            <dd v-if="data.backup.latest">{{ formatDateTime(data.backup.latest.modTime) }} · {{ formatBytes(data.backup.latest.size) }}</dd>
            <dd v-else>{{ t('common.never') }}</dd>
            <dt>{{ t('system.backupCount') }}</dt><dd>{{ data.backup.count }} / {{ data.backup.keep }}</dd>
            <dt>{{ t('system.rawDays') }}</dt><dd>{{ data.backup.rawDays }}</dd>
          </dl>
          <p v-if="data.backup.latest" class="muted small mono">{{ data.backup.latest.name }}</p>
        </section>

        <section class="panel">
          <h2>{{ t('system.turnstile') }}</h2>
          <dl class="kv">
            <dt>{{ t('system.turnstileMode') }}</dt>
            <dd><span class="badge" :class="data.turnstile.mode === 'live' ? 'badge-published' : data.turnstile.mode === 'test' ? 'badge-pending' : 'badge-rejected'">{{ t(modeLabel(data.turnstile.mode)) }}</span></dd>
            <dt>{{ t('system.writesReady') }}</dt><dd>{{ data.turnstile.writesReady ? t('common.yes') : t('common.no') }}</dd>
            <dt>{{ t('system.commentsEnabled') }}</dt>
            <dd>
              <button class="btn btn-small" type="button" :disabled="busy" @click="toggleSetting('commentsEnabled')">
                {{ data.settings.commentsEnabled ? t('system.enabled') : t('system.disabled') }}
              </button>
            </dd>
            <dt>{{ t('system.guestbookEnabled') }}</dt>
            <dd>
              <button class="btn btn-small" type="button" :disabled="busy" @click="toggleSetting('guestbookEnabled')">
                {{ data.settings.guestbookEnabled ? t('system.enabled') : t('system.disabled') }}
              </button>
            </dd>
          </dl>
        </section>

        <section class="panel">
          <h2>{{ t('system.security') }}</h2>
          <h3>{{ t('system.last24h') }}</h3>
          <ul class="event-list">
            <li v-for="[kind, count] in eventEntries(data.security.last24h)" :key="kind"><span>{{ eventLabel(kind) }}</span><strong>{{ formatNumber(count) }}</strong></li>
            <li v-if="!eventEntries(data.security.last24h).length" class="muted">{{ t('system.noAnomalies') }}</li>
          </ul>
          <h3>{{ t('system.last7d') }}</h3>
          <ul class="event-list">
            <li v-for="[kind, count] in eventEntries(data.security.last7d)" :key="kind"><span>{{ eventLabel(kind) }}</span><strong>{{ formatNumber(count) }}</strong></li>
            <li v-if="!eventEntries(data.security.last7d).length" class="muted">{{ t('system.noAnomalies') }}</li>
          </ul>
          <h3>{{ t('system.httpErrors') }}</h3>
          <dl class="kv">
            <dt>{{ t('system.clientErrors') }}</dt><dd>{{ formatNumber(data.http.clientErrors) }}</dd>
            <dt>{{ t('system.serverErrors') }}</dt><dd>{{ formatNumber(data.http.serverErrors) }}</dd>
          </dl>
        </section>

        <section class="panel">
          <h2>{{ t('system.articlesSync') }}</h2>
          <dl class="kv">
            <dt>{{ t('system.lastSync') }}</dt><dd>{{ data.articlesSync.lastAt ? formatDateTime(data.articlesSync.lastAt) : t('common.never') }}</dd>
            <dt>{{ t('system.syncError') }}</dt><dd>{{ data.articlesSync.lastErr || '—' }}</dd>
          </dl>
        </section>
      </div>
    </template>
  </div>
</template>
