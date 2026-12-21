<script setup>
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { api } from '../api'
import { t } from '../i18n'
import { formatDateTime } from '../format'

const templates = ref([])
const variables = ref([])
const category = ref('')
const localeFilter = ref('')
const loading = ref(true)
const error = ref(false)
const actionError = ref('')
const savedNote = ref('')

const editingId = ref(null) // null = none, 0 = new
const activeField = ref('html')
const form = reactive({
  templateKey: '', locale: 'zh', name: '', subject: '', html: '', text: '', isActive: true,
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
const busy = ref(false)
const versions = ref([])
const showVersions = ref(false)
const testTo = ref('')
const testing = ref(false)
const testNote = ref('')

const subjectInput = ref(null)
const htmlInput = ref(null)
const textInput = ref(null)

const isSystem = computed(() => {
  const current = templates.value.find((item) => item.id === editingId.value)
  return current ? current.category === 'system' : false
})

async function load() {
  loading.value = true
  error.value = false
  try {
    const params = new URLSearchParams()
    if (category.value) params.set('category', category.value)
    if (localeFilter.value) params.set('locale', localeFilter.value)
    const data = await api(`/api/email/templates?${params.toString()}`)
    templates.value = data.items || []
    variables.value = data.variables || []
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

function selectTemplate(item) {
  editingId.value = item.id
  Object.assign(form, {
    templateKey: item.templateKey, locale: item.locale, name: item.name, subject: item.subject,
    html: item.html, text: item.text, isActive: item.isActive,
  })
  preview.value = null
  versions.value = []
  showVersions.value = false
  savedNote.value = ''
  actionError.value = ''
  testNote.value = ''
}

function newTemplate() {
  editingId.value = 0
  Object.assign(form, { templateKey: '', locale: 'zh', name: '', subject: '', html: '', text: '', isActive: true })
  preview.value = null
  versions.value = []
  savedNote.value = ''
  actionError.value = ''
}

function insertVar(name) {
  const token = `{{.${name}}}`
  const target = activeField.value === 'subject' ? subjectInput.value : activeField.value === 'text' ? textInput.value : htmlInput.value
  const field = activeField.value === 'subject' ? 'subject' : activeField.value === 'text' ? 'text' : 'html'
  const el = target
  const value = form[field] || ''
  if (el && typeof el.selectionStart === 'number') {
    const start = el.selectionStart
    const end = el.selectionEnd
    form[field] = value.slice(0, start) + token + value.slice(end)
    requestAnimationFrame(() => {
      el.focus()
      el.selectionStart = el.selectionEnd = start + token.length
    })
  } else {
    form[field] = value + token
  }
}

function payload() {
  return {
    templateKey: form.templateKey.trim(),
    locale: form.locale,
    name: form.name.trim(),
    subject: form.subject,
    html: form.html,
    text: form.text,
    isActive: form.isActive,
  }
}

async function save() {
  if (busy.value) return
  busy.value = true
  actionError.value = ''
  savedNote.value = ''
  try {
    const body = payload()
    const saved = editingId.value === 0
      ? await api('/api/email/templates', { method: 'POST', body })
      : await api(`/api/email/templates/${editingId.value}`, { method: 'PATCH', body })
    savedNote.value = t('email.templateSaved', { v: saved.version })
    await load()
    selectTemplate(saved)
    savedNote.value = t('email.templateSaved', { v: saved.version })
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    busy.value = false
  }
}

async function duplicate() {
  if (!editingId.value || busy.value) return
  busy.value = true
  actionError.value = ''
  try {
    const copy = await api(`/api/email/templates/${editingId.value}/duplicate`, { method: 'POST' })
    await load()
    selectTemplate(copy)
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    busy.value = false
  }
}

async function restore() {
  if (!editingId.value || busy.value) return
  if (!window.confirm(t('email.restore') + '?')) return
  busy.value = true
  actionError.value = ''
  try {
    const restored = await api(`/api/email/templates/${editingId.value}/restore`, { method: 'POST' })
    await load()
    selectTemplate(restored)
    savedNote.value = t('email.templateSaved', { v: restored.version })
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    busy.value = false
  }
}

async function removeTemplate() {
  if (!editingId.value || busy.value) return
  if (!window.confirm(`${t('email.deleteTemplate')} “${form.name}”?`)) return
  busy.value = true
  actionError.value = ''
  try {
    await api(`/api/email/templates/${editingId.value}`, { method: 'DELETE' })
    editingId.value = null
    await load()
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    busy.value = false
  }
}

async function renderPreview() {
  if (previewLoading.value) return
  previewLoading.value = true
  actionError.value = ''
  try {
    preview.value = await api('/api/email/templates/preview', { method: 'POST', body: payload() })
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    previewLoading.value = false
  }
}

async function loadVersions() {
  if (!editingId.value) return
  showVersions.value = !showVersions.value
  if (!showVersions.value) return
  try {
    const data = await api(`/api/email/templates/${editingId.value}/versions`)
    versions.value = data.items || []
  } catch {
    actionError.value = t('common.error')
  }
}

async function sendTest() {
  if (!editingId.value || testing.value || !testTo.value.trim()) return
  testing.value = true
  actionError.value = ''
  testNote.value = ''
  try {
    await api(`/api/email/templates/${editingId.value}/test`, { method: 'POST', body: { to: testTo.value.trim() } })
    testNote.value = t('email.sentQueued', { id: '…' })
  } catch (e) {
    actionError.value = e.message || t('common.error')
  } finally {
    testing.value = false
  }
}

onMounted(load)
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">Email</p>
        <h1>{{ t('email.templates') }}</h1>
      </div>
      <div class="head-actions">
        <button class="btn btn-primary" type="button" @click="newTemplate">{{ t('email.templateNew') }}</button>
        <button class="btn" type="button" @click="load">{{ t('common.refresh') }}</button>
      </div>
    </div>

    <p class="note">{{ t('email.templateHint') }}</p>
    <p v-if="actionError" class="form-error" role="alert">{{ actionError }}</p>

    <div class="filters">
      <label class="field field-inline">
        <span>{{ t('email.templateCategory') }}</span>
        <select v-model="category" class="input" @change="load">
          <option value="">{{ t('common.all') }}</option>
          <option value="system">{{ t('email.category.system') }}</option>
          <option value="personal">{{ t('email.category.personal') }}</option>
        </select>
      </label>
      <label class="field field-inline">
        <span>{{ t('email.locale') }}</span>
        <select v-model="localeFilter" class="input" @change="load">
          <option value="">{{ t('common.all') }}</option>
          <option value="zh">{{ t('email.localeZh') }}</option>
          <option value="en">{{ t('email.localeEn') }}</option>
        </select>
      </label>
    </div>

    <div class="template-layout">
      <section class="panel template-list">
        <p v-if="loading" class="state-box">{{ t('common.loading') }}</p>
        <div v-else-if="error" class="state-box"><button class="btn" type="button" @click="load">{{ t('common.retry') }}</button></div>
        <ul v-else class="tpl-list">
          <li v-for="item in templates" :key="item.id">
            <button class="tpl-item" :class="{ active: editingId === item.id }" type="button" @click="selectTemplate(item)">
              <span class="tpl-item-head">
                <strong>{{ item.name }}</strong>
                <span class="badge" :class="item.category === 'system' ? 'badge-plain' : 'badge-admin'">{{ t(`email.category.${item.category}`) }}</span>
              </span>
              <span class="cell-sub">{{ item.templateKey }} · {{ item.locale === 'zh' ? '中文' : 'EN' }} · v{{ item.version }}</span>
              <span v-if="!item.isActive" class="badge badge-pending">{{ t('email.active') }}: {{ t('common.no') }}</span>
            </button>
          </li>
          <li v-if="!templates.length" class="muted small">{{ t('common.empty') }}</li>
        </ul>
      </section>

      <section v-if="editingId !== null" class="panel template-editor">
        <div class="panel-head">
          <h2>{{ editingId === 0 ? t('email.templateNew') : t('email.templateEdit') }}</h2>
          <span v-if="savedNote" class="form-success">{{ savedNote }}</span>
        </div>
        <div class="form-grid">
          <label class="field">
            <span>{{ t('email.templateKey') }}</span>
            <input v-model="form.templateKey" class="input" type="text" :disabled="editingId !== 0" maxlength="64" placeholder="custom_note" />
          </label>
          <label class="field">
            <span>{{ t('email.locale') }}</span>
            <select v-model="form.locale" class="input" :disabled="editingId !== 0">
              <option value="zh">{{ t('email.localeZh') }}</option>
              <option value="en">{{ t('email.localeEn') }}</option>
            </select>
          </label>
          <label class="field">
            <span>{{ t('email.templateName') }}</span>
            <input v-model="form.name" class="input" type="text" maxlength="100" />
          </label>
          <label class="field field-check">
            <span>{{ t('email.active') }}</span>
            <input v-model="form.isActive" type="checkbox" />
          </label>
        </div>

        <div class="var-bar">
          <span class="muted small">{{ t('email.variables') }}:</span>
          <button v-for="v in variables" :key="v" class="var-chip" type="button" @click="insertVar(v)">{{ v }}</button>
        </div>

        <label class="field">
          <span>{{ t('email.subjectTemplate') }}</span>
          <input ref="subjectInput" v-model="form.subject" class="input" type="text" maxlength="300" @focus="activeField = 'subject'" />
        </label>
        <label class="field">
          <span>{{ t('email.htmlBody') }}</span>
          <textarea ref="htmlInput" v-model="form.html" class="input textarea mono-area" rows="12" spellcheck="false" @focus="activeField = 'html'"></textarea>
        </label>
        <label class="field">
          <span>{{ t('email.textBody') }}</span>
          <textarea ref="textInput" v-model="form.text" class="input textarea mono-area" rows="7" spellcheck="false" @focus="activeField = 'text'"></textarea>
        </label>

        <div class="moderation-actions">
          <button class="btn btn-primary" type="button" :disabled="busy" @click="save">{{ t('email.saveTemplate') }}</button>
          <button class="btn" type="button" :disabled="previewLoading" @click="renderPreview">{{ previewLoading ? t('common.loading') : t('email.previewButton') }}</button>
          <button v-if="editingId !== 0" class="btn" type="button" :disabled="busy" @click="duplicate">{{ t('email.duplicate') }}</button>
          <button v-if="isSystem" class="btn" type="button" :disabled="busy" @click="restore">{{ t('email.restore') }}</button>
          <button v-if="!isSystem && editingId !== 0" class="btn btn-danger" type="button" :disabled="busy" @click="removeTemplate">{{ t('email.deleteTemplate') }}</button>
          <button v-if="editingId !== 0" class="btn" type="button" @click="loadVersions">{{ t('email.versions') }}</button>
        </div>

        <div class="inline-form">
          <input v-model="testTo" class="input" type="email" :placeholder="t('email.testTo')" />
          <button class="btn" type="button" :disabled="testing || !testTo.trim()" @click="sendTest">{{ testing ? t('common.sending') : t('email.testSend') }}</button>
          <span v-if="testNote" class="form-success">{{ testNote }}</span>
        </div>

        <ul v-if="showVersions" class="mini-list">
          <li v-for="v in versions" :key="v.id">
            <span class="badge badge-plain">v{{ v.version }}</span>
            <span class="small muted">{{ formatDateTime(v.createdAt) }} · {{ v.author }}</span>
            <span class="small"> — {{ v.subject }}</span>
          </li>
          <li v-if="!versions.length" class="muted small">{{ t('common.empty') }}</li>
        </ul>
      </section>

      <section v-if="editingId !== null" class="panel template-preview">
        <div class="panel-head"><h2>{{ t('email.preview') }}</h2></div>
        <template v-if="preview">
          <p class="preview-subject"><strong>{{ preview.subject }}</strong></p>
          <iframe class="preview-frame" sandbox="" :src="previewUrl" :title="t('email.preview')"></iframe>
          <details class="preview-text">
            <summary>{{ t('email.textBody') }}</summary>
            <pre>{{ preview.text }}</pre>
          </details>
        </template>
        <p v-else class="muted small">{{ t('email.previewButton') }}</p>
      </section>
      <section v-else class="panel template-editor">
        <p class="state-box">{{ t('email.templateList') }}</p>
      </section>
    </div>
  </div>
</template>
