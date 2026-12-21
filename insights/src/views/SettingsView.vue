<script setup>
import { onMounted, reactive, ref } from 'vue'
import { api } from '../api'
import { t } from '../i18n'
import { formatDateTime, formatNumber } from '../format'

const loading = ref(true)
const error = ref(false)
const saving = ref(false)
const savedNote = ref('')
const actionError = ref('')
const data = ref(null)
const ownerGrant = ref(null)
const grantBusy = ref(false)
const copied = ref(false)

const form = reactive({
  ownerDisplayName: 'BillW Gong',
  ownerAvatarUrl: '/v1/avatars/owner',
  emailFromName: 'BillW Gong',
  emailFromAddress: 'notifications@billw.top',
  requireModeration: true,
  commentsEnabled: true,
  guestbookEnabled: true,
})

async function load() {
  loading.value = true
  error.value = false
  try {
    const res = await api('/api/settings')
    data.value = res
    const s = res.settings || {}
    form.ownerDisplayName = s.ownerDisplayName || ''
    form.ownerAvatarUrl = s.ownerAvatarUrl || ''
    form.emailFromName = s.emailFromName || ''
    form.emailFromAddress = s.emailFromAddress || ''
    form.requireModeration = Boolean(s.requireModeration)
    form.commentsEnabled = Boolean(s.commentsEnabled)
    form.guestbookEnabled = Boolean(s.guestbookEnabled)
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

async function save() {
  if (saving.value) return
  saving.value = true
  savedNote.value = ''
  actionError.value = ''
  try {
    await api('/api/settings', { method: 'PATCH', body: { ...form } })
    savedNote.value = t('settings.saved')
    await load()
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    saving.value = false
  }
}

async function grantOwnerMode() {
  if (grantBusy.value) return
  grantBusy.value = true
  actionError.value = ''
  copied.value = false
  try {
    const res = await api('/api/owner/grant', { method: 'POST' })
    ownerGrant.value = res
    window.open(res.activateUrl, '_blank', 'noopener')
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    grantBusy.value = false
  }
}

async function copyGrant() {
  if (!ownerGrant.value) return
  try {
    await navigator.clipboard.writeText(ownerGrant.value.activateUrl)
    copied.value = true
  } catch {}
}

function badge(value) {
  return value ? 'badge-published' : 'badge-pending'
}

onMounted(load)
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">Configuration</p>
        <h1>{{ t('settings.title') }}</h1>
      </div>
      <button class="btn" type="button" @click="load">{{ t('common.refresh') }}</button>
    </div>

    <p v-if="actionError" class="form-error" role="alert">{{ actionError }}</p>
    <p v-if="loading" class="state-box">{{ t('common.loading') }}</p>
    <div v-else-if="error" class="state-box">
      <p>{{ t('common.error') }}</p>
      <button class="btn" type="button" @click="load">{{ t('common.retry') }}</button>
    </div>
    <template v-else-if="data">
      <div v-if="data.counts" class="stat-grid">
        <div class="stat"><span class="stat-label">{{ t('settings.visitors') }}</span><strong>{{ formatNumber(data.counts.visitors) }}</strong></div>
        <div class="stat"><span class="stat-label">{{ t('settings.emailVerified') }}</span><strong>{{ formatNumber(data.counts.emailVerified) }}</strong></div>
        <div class="stat"><span class="stat-label">{{ t('settings.manualVerified') }}</span><strong>{{ formatNumber(data.counts.manuallyVerified) }}</strong></div>
        <div class="stat"><span class="stat-label">{{ t('settings.mailQueued') }}</span><strong>{{ formatNumber(data.counts.mailQueued) }}</strong></div>
      </div>

      <section class="panel">
        <div class="panel-head">
          <h2>{{ t('settings.ownerMode') }}</h2>
          <span v-if="copied" class="form-success">{{ t('common.copied') }}</span>
        </div>
        <p class="muted small">{{ t('settings.ownerModeDesc') }}</p>
        <div class="moderation-actions">
          <a class="btn" :href="data.site.siteUrl + '/owner'" target="_blank" rel="noopener">{{ t('owner.open') || 'Owner page' }}</a>
          <button class="btn btn-primary" type="button" :disabled="grantBusy" @click="grantOwnerMode">{{ t('settings.ownerModeButton') }}</button>
          <a class="btn" href="https://www.billw.top/guestbook" target="_blank" rel="noopener">billw.top/guestbook</a>
        </div>
        <p class="muted small">{{ t('settings.ownerModeHint', { minutes: 5 }) }}</p>
        <div v-if="ownerGrant" class="inline-form">
          <input class="input mono" type="text" readonly :value="ownerGrant.activateUrl" />
          <button class="btn btn-small" type="button" @click="copyGrant">{{ t('common.copy') }}</button>
        </div>
      </section>

      <section class="panel">
        <div class="panel-head">
          <h2>{{ t('settings.configStatus') }}</h2>
          <span v-if="savedNote" class="form-success">{{ savedNote }}</span>
        </div>
        <dl class="kv">
          <dt>{{ t('settings.siteUrl') }}</dt><dd>{{ data.site.siteUrl }}</dd>
          <dt>{{ t('settings.publicUrl') }}</dt><dd>{{ data.site.publicUrl }}</dd>
          <dt>{{ t('settings.turnstile') }}</dt><dd><span class="badge" :class="badge(data.turnstile.writesReady)">{{ data.turnstile.writesReady ? t('system.modeLive') : t('system.modeDisabled') }}</span></dd>
          <dt>{{ t('settings.smtp') }}</dt><dd><span class="badge" :class="badge(data.mail.smtpConfigured)">{{ data.mail.smtpConfigured ? t('common.yes') : t('common.no') }}</span></dd>
          <dt>{{ t('settings.worker') }}</dt><dd><span class="badge" :class="badge(data.mail.workerEnabled)">{{ data.mail.workerEnabled ? t('common.yes') : t('common.no') }}</span></dd>
          <dt>{{ t('settings.jmap') }}</dt><dd><span class="badge" :class="badge(data.mail.jmapConfigured)">{{ data.mail.jmapConfigured ? t('common.yes') : t('common.no') }}</span></dd>
          <dt>{{ t('email.from') }}</dt><dd>{{ data.mail.fromName }} &lt;{{ data.mail.fromAddress }}&gt;</dd>
        </dl>
      </section>

      <div class="system-grid">
        <section class="panel">
          <h2>{{ t('settings.profile') }}</h2>
          <div class="form-grid">
            <label class="field">
              <span>{{ t('settings.ownerName') }}</span>
              <input v-model="form.ownerDisplayName" class="input" type="text" maxlength="24" />
            </label>
            <label class="field">
              <span>{{ t('settings.ownerAvatar') }}</span>
              <input v-model="form.ownerAvatarUrl" class="input" type="text" maxlength="300" />
            </label>
          </div>
          <p class="muted small">{{ t('settings.avatarHint') }}</p>
        </section>

        <section class="panel">
          <h2>{{ t('settings.emailIdentity') }}</h2>
          <div class="form-grid">
            <label class="field">
              <span>{{ t('settings.fromName') }}</span>
              <input v-model="form.emailFromName" class="input" type="text" maxlength="24" />
            </label>
            <label class="field">
              <span>{{ t('settings.fromAddress') }}</span>
              <input v-model="form.emailFromAddress" class="input" type="email" maxlength="254" />
            </label>
          </div>
        </section>

        <section class="panel">
          <h2>{{ t('settings.features') }}</h2>
          <label class="check-line"><input v-model="form.commentsEnabled" type="checkbox" /><span>{{ t('system.commentsEnabled') }}</span></label>
          <label class="check-line"><input v-model="form.guestbookEnabled" type="checkbox" /><span>{{ t('system.guestbookEnabled') }}</span></label>
          <label class="check-line"><input v-model="form.requireModeration" type="checkbox" /><span>{{ t('settings.requireModeration') }}</span></label>
          <p class="muted small">{{ t('settings.requireModerationHint') }}</p>
        </section>
      </div>

      <div class="moderation-actions">
        <button class="btn btn-primary" type="button" :disabled="saving" @click="save">{{ saving ? t('common.sending') : t('settings.save') }}</button>
        <span v-if="savedNote" class="form-success">{{ savedNote }}</span>
      </div>
    </template>
  </div>
</template>
