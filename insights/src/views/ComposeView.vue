<script setup>
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api, apiUpload } from '../api'
import { t } from '../i18n'
import { formatBytes, formatDateTime } from '../format'

const route = useRoute()

const templates = ref([])
const outbox = ref([])
const loading = ref(true)
const actionError = ref('')
const resultJobId = ref(null)
const busy = ref(false)
const uploading = ref(false)

const form = reactive({
  fromIdentity: 'notifications',
  to: '', cc: '', bcc: '',
  mode: 'plain',
  templateId: '',
  vars: { recipient_name: '', message: '', action_label: '', action_url: '' },
  subject: '', text: '', html: '',
  attachments: [],
  confirmed: false,
})
const preview = ref(null)
const previewUrl = ref('')
const previewLoading = ref(false)

watch(preview, (value) => {
  if (previewUrl.value) URL.revokeObjectURL(previewUrl.value)
  previewUrl.value = value?.html ? URL.createObjectURL(new Blob([value.html], { type: 'text/html' })) : ''
})
onUnmounted(() => {
  if (previewUrl.value) URL.revokeObjectURL(previewUrl.value)
})

const selectedTemplate = computed(() => templates.value.find((item) => item.id === Number(form.templateId)) || null)

function splitAddresses(value) {
  return String(value || '').split(/[,\n;]+/).map((s) => s.trim()).filter(Boolean)
}

async function load() {
  loading.value = true
  try {
    const [tpl, out] = await Promise.all([
      api('/api/email/templates'),
      api('/api/email/outbox?limit=30'),
    ])
    templates.value = (tpl.items || []).filter((item) => item.isActive)
    outbox.value = out.items || []
  } catch {
    actionError.value = t('common.error')
  } finally {
    loading.value = false
  }
}

async function renderTemplate() {
  const tpl = selectedTemplate.value
  if (!tpl) {
    actionError.value = t('email.pickTemplate')
    return
  }
  previewLoading.value = true
  actionError.value = ''
  try {
    const res = await api('/api/email/templates/preview', {
      method: 'POST',
      body: { ...tpl, vars: { ...form.vars } },
    })
    preview.value = res
    form.subject = res.subject
    form.html = res.html
    form.text = res.text
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    previewLoading.value = false
  }
}

async function uploadFiles(event) {
  const files = Array.from(event.target.files || [])
  event.target.value = ''
  if (!files.length) return
  uploading.value = true
  actionError.value = ''
  try {
    for (const file of files) {
      if (file.size > 8 * 1024 * 1024) {
        actionError.value = `${file.name}: > 8 MB`
        continue
      }
      const fd = new FormData()
      fd.append('file', file)
      const att = await apiUpload('/api/email/attachments', fd)
      form.attachments.push(att)
    }
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    uploading.value = false
  }
}

function removeAttachment(id) {
  form.attachments = form.attachments.filter((item) => item.id !== id)
}

function validate() {
  if (!form.subject.trim()) return t('email.subject')
  if (!form.text.trim() && !form.html.trim()) return t('email.bodyRequired')
  return ''
}

async function send() {
  if (busy.value) return
  const problem = validate()
  if (problem) {
    actionError.value = problem
    return
  }
  if (!form.confirmed) {
    actionError.value = t('email.confirmSend')
    return
  }
  busy.value = true
  actionError.value = ''
  resultJobId.value = null
  try {
    const body = {
      to: splitAddresses(form.to),
      cc: splitAddresses(form.cc),
      bcc: splitAddresses(form.bcc),
      subject: form.subject.trim(),
      text: form.text,
      html: form.html,
      fromIdentity: form.fromIdentity,
      attachments: form.attachments.map((item) => item.id),
    }
    const res = await api('/api/email/send', { method: 'POST', body })
    resultJobId.value = res.jobId
    form.confirmed = false
    form.attachments = []
    const out = await api('/api/email/outbox?limit=30')
    outbox.value = out.items || []
  } catch (e) {
    actionError.value = e.message || t('email.sendError')
  } finally {
    busy.value = false
  }
}

function statusClass(status) {
  return `badge-${status === 'sent' ? 'published' : status === 'failed' ? 'rejected' : status === 'cancelled' ? 'deleted' : 'pending'}`
}

onMounted(() => {
  if (typeof route.query.to === 'string') form.to = route.query.to
  if (typeof route.query.name === 'string' && !form.vars.recipient_name) form.vars.recipient_name = route.query.name
  load()
})
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">Email</p>
        <h1>{{ t('email.composeTitle') }}</h1>
      </div>
      <div class="head-actions">
        <button class="btn" type="button" @click="load">{{ t('common.refresh') }}</button>
      </div>
    </div>

    <p v-if="actionError" class="form-error" role="alert">{{ actionError }}</p>
    <p v-if="resultJobId" class="note">{{ t('email.sentQueued', { id: resultJobId }) }}</p>

    <section class="panel">
      <div class="form-grid">
        <label class="field">
          <span>{{ t('email.composeFrom') }}</span>
          <select v-model="form.fromIdentity" class="input">
            <option value="me">{{ t('email.composeFromMe') }}</option>
            <option value="notifications">{{ t('email.composeFromNotify') }}</option>
          </select>
        </label>
        <label class="field">
          <span>{{ t('email.to') }} <em class="muted">· {{ t('email.addressesHint') }}</em></span>
          <input v-model="form.to" class="input" type="text" placeholder="name@example.com" />
        </label>
        <label class="field">
          <span>{{ t('email.cc') }}</span>
          <input v-model="form.cc" class="input" type="text" />
        </label>
        <label class="field">
          <span>{{ t('email.bcc') }}</span>
          <input v-model="form.bcc" class="input" type="text" />
        </label>
      </div>

      <div class="segmented" role="group">
        <button class="segmented-btn" :class="{ active: form.mode === 'plain' }" type="button" @click="form.mode = 'plain'">{{ t('email.modePlain') }}</button>
        <button class="segmented-btn" :class="{ active: form.mode === 'template' }" type="button" @click="form.mode = 'template'">{{ t('email.modeTemplate') }}</button>
      </div>

      <div v-if="form.mode === 'template'" class="template-fill">
        <div class="form-grid">
          <label class="field">
            <span>{{ t('email.pickTemplate') }}</span>
            <select v-model="form.templateId" class="input">
              <option value="">{{ t('email.pickTemplate') }}</option>
              <option v-for="tpl in templates" :key="tpl.id" :value="String(tpl.id)">{{ tpl.name }} · {{ tpl.locale }} · {{ tpl.templateKey }}</option>
            </select>
          </label>
          <label class="field">
            <span>{{ t('mail.varRecipient') }}</span>
            <input v-model="form.vars.recipient_name" class="input" type="text" maxlength="100" />
          </label>
          <label class="field">
            <span>{{ t('mail.varActionLabel') }}</span>
            <input v-model="form.vars.action_label" class="input" type="text" maxlength="80" />
          </label>
          <label class="field">
            <span>{{ t('mail.varActionUrl') }}</span>
            <input v-model="form.vars.action_url" class="input" type="url" placeholder="https://www.billw.top/" />
          </label>
        </div>
        <label class="field">
          <span>{{ t('mail.varMessage') }}</span>
          <textarea v-model="form.vars.message" class="input textarea" rows="4"></textarea>
        </label>
        <div class="moderation-actions">
          <button class="btn" type="button" :disabled="previewLoading || !form.templateId" @click="renderTemplate">{{ previewLoading ? t('common.loading') : t('email.renderTemplate') }}</button>
        </div>
        <iframe v-if="preview" class="preview-frame" sandbox="" :src="previewUrl" :title="t('email.previewHtml')"></iframe>
      </div>

      <label class="field">
        <span>{{ t('email.subject') }}</span>
        <input v-model="form.subject" class="input" type="text" maxlength="300" />
      </label>
      <label class="field">
        <span>{{ t('email.composeBody') }} <em class="muted">· {{ form.mode === 'plain' ? t('email.plainBodyPlaceholder') : t('email.textBody') }}</em></span>
        <textarea v-model="form.text" class="input textarea" rows="8"></textarea>
      </label>
      <label v-if="form.mode === 'template' || form.html" class="field">
        <span>{{ t('email.htmlBody') }}</span>
        <textarea v-model="form.html" class="input textarea mono-area" rows="8" spellcheck="false"></textarea>
      </label>

      <h3>{{ t('email.attachments') }}</h3>
      <div class="inline-form">
        <input type="file" multiple @change="uploadFiles" :disabled="uploading" />
        <span v-if="uploading" class="muted small">{{ t('common.loading') }}</span>
        <span class="muted small">{{ t('email.uploadAttachment') }}</span>
      </div>
      <ul v-if="form.attachments.length" class="mini-list">
        <li v-for="att in form.attachments" :key="att.id">
          <span>{{ att.filename }}</span>
          <span class="muted small"> · {{ formatBytes(att.size) }}</span>
          <button class="btn btn-small" type="button" @click="removeAttachment(att.id)">{{ t('email.removeAttachment') }}</button>
        </li>
      </ul>

      <label class="check-line">
        <input v-model="form.confirmed" type="checkbox" />
        <span>{{ t('email.confirmSend') }}</span>
      </label>
      <div class="moderation-actions">
        <button class="btn btn-primary" type="button" :disabled="busy || !form.confirmed" @click="send">{{ busy ? t('common.sending') : t('email.sendNow') }}</button>
      </div>
    </section>

    <section class="panel">
      <div class="panel-head"><h2>{{ t('email.outbox') }}</h2></div>
      <div class="table-wrap">
        <table class="table">
          <thead>
            <tr><th>#</th><th>{{ t('email.recipient') }}</th><th>{{ t('email.subject') }}</th><th>{{ t('common.status') }}</th><th>{{ t('common.time') }}</th><th>{{ t('email.lastErrorCol') }}</th></tr>
          </thead>
          <tbody>
            <tr v-for="job in outbox" :key="job.id">
              <td class="small mono">{{ job.id }}</td>
              <td class="small">{{ job.recipient }}</td>
              <td class="small">{{ job.subject || '—' }}</td>
              <td><span class="badge" :class="statusClass(job.status)">{{ job.status }}</span></td>
              <td class="small muted">{{ formatDateTime(job.createdAt) }}<template v-if="job.sentAt"><br>{{ formatDateTime(job.sentAt) }}</template></td>
              <td class="small error-text max-cell">{{ job.lastError || '—' }}</td>
            </tr>
            <tr v-if="!outbox.length"><td colspan="6" class="empty-state">{{ t('common.empty') }}</td></tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>
