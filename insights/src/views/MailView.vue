<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { api, downloadFile, fileToBase64 } from '../api'
import { t } from '../i18n'
import { formatDateTime } from '../format'

const status = ref(null)
const loadingStatus = ref(true)
const mailboxes = ref([])
const activeMailboxId = ref('')
const emails = ref([])
const emailsTotal = ref(0)
const emailsLoading = ref(false)
const searchQuery = ref('')
const selected = ref(null)
const emailLoading = ref(false)
const mailError = ref('')
const mailNote = ref('')
const moveTarget = ref('')
const identities = ref([])
const templates = ref([])
const contacts = ref([])
const showContacts = ref(false)
const newContact = reactive({ name: '', email: '' })

const composer = reactive({
  open: false,
  title: '',
  fromIdentityId: '',
  fromEmail: '',
  to: '', cc: '', bcc: '',
  subject: '', text: '',
  templateId: '',
  vars: { recipient_name: '', message: '', action_label: '', action_url: '' },
  inReplyTo: '', references: [],
  draftId: '',
  attachments: [],
  sending: false,
  savingDraft: false,
})

const activeMailbox = computed(() => mailboxes.value.find((m) => m.id === activeMailboxId.value) || null)
const activeRole = computed(() => activeMailbox.value?.role || '')
const canUseMail = computed(() => status.value?.configured && status.value?.connected)

function splitAddresses(value) {
  return String(value || '').split(/[,\n;]+/).map((s) => s.trim()).filter(Boolean)
}

function roleLabel(role) {
  return { inbox: 'Inbox', drafts: 'Drafts', sent: 'Sent', junk: 'Spam', trash: 'Trash', archive: 'Archive' }[role] || ''
}

function addressText(list) {
  return (list || []).map((a) => (a.name ? `${a.name} <${a.email}>` : a.email)).join(', ')
}

function addressEmails(list) {
  return (list || []).map((a) => a.email).filter(Boolean)
}

function isUnread(item) {
  return !(item.keywords && item.keywords['$seen'])
}

function isDraft(item) {
  return Boolean(item.keywords && item.keywords['$draft'])
}

async function loadStatus() {
  loadingStatus.value = true
  mailError.value = ''
  try {
    status.value = await api('/api/mail/status')
    if (status.value?.configured && status.value?.connected) {
      await Promise.all([loadMailboxes(), loadIdentities(), loadContacts(), loadTemplates()])
      if (!activeMailboxId.value && mailboxes.value.length) {
        const inbox = mailboxes.value.find((m) => m.role === 'inbox') || mailboxes.value[0]
        await selectMailbox(inbox.id)
      }
    }
  } catch {
    status.value = { configured: false, connected: false }
  } finally {
    loadingStatus.value = false
  }
}

async function loadMailboxes() {
  try {
    const data = await api('/api/mail/mailboxes')
    mailboxes.value = data.items || []
  } catch (e) {
    mailError.value = e.message || t('mail.notConnected')
  }
}

async function loadIdentities() {
  try {
    const data = await api('/api/mail/identities')
    identities.value = data.items || []
    if (!composer.fromIdentityId && identities.value.length) {
      composer.fromIdentityId = identities.value[0].id
      composer.fromEmail = identities.value[0].email
    }
  } catch {}
}

async function loadTemplates() {
  try {
    const data = await api('/api/email/templates')
    templates.value = (data.items || []).filter((item) => item.isActive)
  } catch {}
}

async function loadContacts() {
  try {
    const data = await api('/api/mail/contacts')
    contacts.value = data.items || []
  } catch {}
}

async function loadEmails(append = false) {
  if (!activeMailboxId.value) return
  emailsLoading.value = true
  mailError.value = ''
  try {
    const position = append ? emails.value.length : 0
    const params = new URLSearchParams({ mailboxId: activeMailboxId.value, limit: '30', position: String(position) })
    if (searchQuery.value.trim()) params.set('q', searchQuery.value.trim())
    const data = await api(`/api/mail/emails?${params.toString()}`)
    emails.value = append ? [...emails.value, ...(data.items || [])] : (data.items || [])
    emailsTotal.value = Number(data.total) || emails.value.length
  } catch (e) {
    mailError.value = e.message || t('mail.notConnected')
  } finally {
    emailsLoading.value = false
  }
}

async function selectMailbox(id) {
  activeMailboxId.value = id
  selected.value = null
  moveTarget.value = ''
  await loadEmails(false)
}

async function openEmail(item) {
  if (emailLoading.value) return
  emailLoading.value = true
  mailError.value = ''
  mailNote.value = ''
  try {
    const detail = await api(`/api/mail/emails/${encodeURIComponent(item.id)}`)
    selected.value = detail
    if (isUnread(detail)) {
      await api(`/api/mail/emails/${encodeURIComponent(item.id)}/action`, { method: 'POST', body: { action: 'read' } })
      item.keywords = { ...(item.keywords || {}), $seen: true }
      detail.keywords = { ...(detail.keywords || {}), $seen: true }
      const mb = mailboxes.value.find((m) => m.id === activeMailboxId.value)
      if (mb && mb.unreadEmails > 0) mb.unreadEmails -= 1
    }
  } catch (e) {
    mailError.value = e.message || t('common.error')
  } finally {
    emailLoading.value = false
  }
}

async function emailAction(action, extra = {}) {
  if (!selected.value) return
  mailError.value = ''
  mailNote.value = ''
  try {
    await api(`/api/mail/emails/${encodeURIComponent(selected.value.id)}/action`, { method: 'POST', body: { action, ...extra } })
    if (['trash', 'spam', 'delete', 'move'].includes(action)) {
      selected.value = null
    } else if (action === 'unread') {
      selected.value.keywords = { ...(selected.value.keywords || {}), $seen: false }
    }
    await loadEmails(false)
    await loadMailboxes()
  } catch (e) {
    mailError.value = e.message || t('common.error')
  }
}

function moveSelected() {
  if (!moveTarget.value) return
  emailAction('move', { mailboxId: moveTarget.value })
}

function defaultIdentityId() {
  if (composer.fromIdentityId) return composer.fromIdentityId
  return identities.value[0]?.id || ''
}

function setFrom(identityId) {
  composer.fromIdentityId = identityId
  const found = identities.value.find((i) => i.id === identityId)
  composer.fromEmail = found?.email || composer.fromEmail
}

function openComposer(mode, base = null) {
  mailError.value = ''
  mailNote.value = ''
  Object.assign(composer, {
    open: true, to: '', cc: '', bcc: '', subject: '', text: '',
    templateId: '', inReplyTo: '', references: [], draftId: '', attachments: [],
    vars: { recipient_name: '', message: '', action_label: '', action_url: '' },
  })
  setFrom(defaultIdentityId())
  if (mode === 'new') {
    composer.title = t('mail.compose')
    return
  }
  if (mode === 'draft' && base) {
    composer.title = t('mail.editDraft')
    composer.draftId = base.id
    composer.to = addressEmails(base.to).join(', ')
    composer.cc = addressEmails(base.cc).join(', ')
    composer.bcc = addressEmails(base.bcc).join(', ')
    composer.subject = base.subject || ''
    composer.text = base.text || ''
    composer.inReplyTo = base.inReplyTo?.[0] || ''
    composer.references = base.references || []
    return
  }
  if (mode === 'reply' || mode === 'replyAll') {
    const own = new Set(identities.value.map((i) => i.email.toLowerCase()))
    const quoted = (base.text || '').split('\n').map((line) => `> ${line}`).join('\n')
    composer.to = addressEmails(base.from).join(', ')
    if (mode === 'replyAll') {
      const extra = [...addressEmails(base.to), ...addressEmails(base.cc)].filter((e) => !own.has(e.toLowerCase()) && !addressEmails(base.from).includes(e))
      composer.cc = Array.from(new Set(extra)).join(', ')
    }
    const subject = base.subject || ''
    composer.subject = /^re:/i.test(subject) ? subject : `Re: ${subject}`
    composer.text = `\n\nOn ${formatDateTime(base.receivedAt)}, ${addressText(base.from)} wrote:\n${quoted}`
    composer.inReplyTo = base.messageId || ''
    composer.references = [...(base.references || []), ...(base.messageId ? [base.messageId] : [])]
    composer.title = t('mail.reply')
    return
  }
  if (mode === 'forward') {
    const quoted = (base.text || '').split('\n').map((line) => `> ${line}`).join('\n')
    const subject = base.subject || ''
    composer.subject = /^fwd:/i.test(subject) ? subject : `Fwd: ${subject}`
    composer.text = `\n\n---------- Forwarded message ----------\nFrom: ${addressText(base.from)}\nDate: ${formatDateTime(base.receivedAt)}\nSubject: ${subject}\n\n${quoted}`
    composer.title = t('mail.forward')
  }
}

function closeComposer() {
  composer.open = false
}

async function addComposerFiles(event) {
  const files = Array.from(event.target.files || [])
  event.target.value = ''
  let total = composer.attachments.reduce((sum, a) => sum + (a.size || 0), 0)
  for (const file of files) {
    if (file.size > 8 * 1024 * 1024) {
      mailError.value = `${file.name}: > 8 MB`
      continue
    }
    total += file.size
    if (total > 16 * 1024 * 1024) {
      mailError.value = '> 16 MB'
      break
    }
    try {
      const contentBase64 = await fileToBase64(file)
      composer.attachments.push({ filename: file.name, contentType: file.type || 'application/octet-stream', contentBase64, size: file.size })
    } catch {
      mailError.value = t('common.error')
    }
  }
}

function removeComposerAttachment(index) {
  composer.attachments.splice(index, 1)
}

function useContact(contact) {
  const current = splitAddresses(composer.to)
  if (!current.includes(contact.email)) current.push(contact.email)
  composer.to = current.join(', ')
  if (!composer.vars.recipient_name) composer.vars.recipient_name = contact.name || ''
}

async function addContact() {
  if (!newContact.email.trim()) return
  try {
    await api('/api/mail/contacts', { method: 'POST', body: { name: newContact.name.trim(), email: newContact.email.trim(), note: '' } })
    newContact.name = ''
    newContact.email = ''
    await loadContacts()
  } catch (e) {
    mailError.value = e.message || t('common.error')
  }
}

async function removeContact(contact) {
  try {
    await api(`/api/mail/contacts/${contact.id}`, { method: 'DELETE' })
    await loadContacts()
  } catch (e) {
    mailError.value = e.message || t('common.error')
  }
}

function selectedTemplate() {
  return templates.value.find((item) => item.id === Number(composer.templateId)) || null
}

async function composePayload() {
  const body = {
    fromEmail: composer.fromEmail,
    identityId: composer.fromIdentityId,
    to: splitAddresses(composer.to),
    cc: splitAddresses(composer.cc),
    bcc: splitAddresses(composer.bcc),
    subject: composer.subject.trim(),
    text: composer.text,
    html: '',
    inReplyTo: composer.inReplyTo || '',
    references: composer.references || [],
    draftId: composer.draftId || '',
    attachments: composer.attachments.map((a) => ({ filename: a.filename, contentType: a.contentType, contentBase64: a.contentBase64 })),
  }
  const tpl = selectedTemplate()
  if (tpl) {
    const rendered = await api('/api/email/templates/preview', { method: 'POST', body: { ...tpl, vars: { ...composer.vars } } })
    body.subject = body.subject || rendered.subject
    body.html = rendered.html
    body.text = composer.text.trim() ? `${composer.text}\n\n${rendered.text}` : rendered.text
  }
  if (!body.subject) throw new Error(t('email.subject'))
  if (!body.text.trim() && !body.html) throw new Error(t('email.bodyRequired'))
  return body
}

async function sendMail() {
  if (composer.sending) return
  composer.sending = true
  mailError.value = ''
  mailNote.value = ''
  try {
    const body = await composePayload()
    await api('/api/mail/send', { method: 'POST', body })
    composer.open = false
    mailNote.value = t('mail.sent')
    await loadMailboxes()
    await loadEmails(false)
  } catch (e) {
    mailError.value = e.message || t('mail.sendFailed')
  } finally {
    composer.sending = false
  }
}

async function saveDraft() {
  if (composer.savingDraft) return
  composer.savingDraft = true
  mailError.value = ''
  mailNote.value = ''
  try {
    const body = await composePayload()
    if (composer.draftId) {
      await api(`/api/mail/drafts/${encodeURIComponent(composer.draftId)}`, { method: 'PATCH', body })
    } else {
      await api('/api/mail/drafts', { method: 'POST', body })
    }
    composer.open = false
    mailNote.value = t('mail.draftSaved')
    await loadMailboxes()
    await loadEmails(false)
  } catch (e) {
    mailError.value = e.message || t('common.error')
  } finally {
    composer.savingDraft = false
  }
}

function downloadAttachment(att) {
  const params = new URLSearchParams({ blobId: att.blobId, name: att.name || 'attachment', type: att.contentType || '' })
  downloadFile(`/api/mail/attachments?${params.toString()}`, att.name || 'attachment').catch(() => {
    mailError.value = t('common.error')
  })
}

onMounted(loadStatus)
</script>

<template>
  <div class="mail-page">
    <div class="view-head">
      <div>
        <p class="eyebrow">BillW Mail</p>
        <h1>{{ t('mail.title') }}</h1>
      </div>
      <div class="head-actions">
        <button v-if="canUseMail" class="btn btn-primary" type="button" @click="openComposer('new')">{{ t('mail.compose') }}</button>
        <button v-if="canUseMail" class="btn" type="button" @click="showContacts = !showContacts">{{ t('mail.contacts') }}</button>
        <button class="btn" type="button" @click="loadStatus">{{ t('mail.refresh') }}</button>
      </div>
    </div>

    <p v-if="mailError" class="form-error" role="alert">{{ mailError }}</p>
    <p v-if="mailNote" class="note">{{ mailNote }}</p>

    <p v-if="loadingStatus" class="state-box">{{ t('common.loading') }}</p>
    <div v-else-if="!status?.configured" class="state-box mail-empty-state">
      <p>{{ t('mail.notConfigured') }}</p>
      <p class="muted small">{{ t('mail.connectHint') }}</p>
    </div>
    <div v-else-if="!status?.connected" class="state-box mail-empty-state">
      <p>{{ t('mail.notConnected') }}</p>
      <p class="muted small">{{ t('mail.connectHint') }}</p>
    </div>

    <template v-else>
      <div v-if="showContacts" class="panel contacts-panel">
        <div class="panel-head">
          <h2>{{ t('mail.contacts') }}</h2>
          <button class="btn btn-small" type="button" @click="showContacts = false">{{ t('common.close') }}</button>
        </div>
        <form class="filters" @submit.prevent="addContact">
          <input v-model="newContact.name" class="input" type="text" :placeholder="t('mail.contactName')" maxlength="100" />
          <input v-model="newContact.email" class="input" type="email" :placeholder="t('mail.contactEmail')" required />
          <button class="btn btn-primary" type="submit">{{ t('mail.addContact') }}</button>
        </form>
        <ul class="mini-list contacts-list">
          <li v-for="c in contacts" :key="c.id">
            <strong>{{ c.name || c.email }}</strong>
            <span v-if="c.name" class="muted small"> &lt;{{ c.email }}&gt;</span>
            <button class="btn btn-small" type="button" @click="useContact(c)">{{ t('mail.useContact') }}</button>
            <button class="btn btn-small btn-danger" type="button" @click="removeContact(c)">{{ t('mail.removeContact') }}</button>
          </li>
          <li v-if="!contacts.length" class="muted small">{{ t('mail.contactsEmpty') }}</li>
        </ul>
      </div>

      <div class="mail-layout">
        <aside class="panel mail-folders" aria-label="Mailboxes">
          <button
            v-for="mb in mailboxes"
            :key="mb.id"
            class="mail-folder"
            :class="{ active: mb.id === activeMailboxId }"
            type="button"
            @click="selectMailbox(mb.id)"
          >
            <span class="mail-folder-name">{{ mb.name || roleLabel(mb.role) || 'Folder' }}</span>
            <span v-if="mb.unreadEmails" class="mail-unread">{{ mb.unreadEmails }}</span>
            <span v-else class="muted small">{{ mb.totalEmails }}</span>
          </button>
          <p class="muted small mail-account">{{ t('mail.account') }}: {{ status.account }}</p>
        </aside>

        <section class="panel mail-list-panel">
          <form class="search-form mail-search" @submit.prevent="loadEmails(false)">
            <input v-model="searchQuery" class="input" type="search" :placeholder="t('mail.search')" />
            <button class="btn btn-small" type="submit">{{ t('common.search') }}</button>
          </form>
          <p v-if="emailsLoading" class="muted small">{{ t('common.loading') }}</p>
          <p v-else-if="!emails.length" class="muted small mail-empty">{{ t('mail.empty') }}</p>
          <ul v-else class="mail-items">
            <li v-for="item in emails" :key="item.id">
              <button class="mail-item" :class="{ unread: isUnread(item), active: selected && selected.id === item.id }" type="button" @click="openEmail(item)">
                <span class="mail-item-top">
                  <strong>{{ addressText(item.from) || '—' }}</strong>
                  <time class="muted small">{{ formatDateTime(item.receivedAt) }}</time>
                </span>
                <span class="mail-item-subject">{{ item.subject || '(no subject)' }}</span>
                <span class="mail-item-preview">{{ item.preview }}</span>
                <span v-if="isDraft(item) || item.hasAttachment" class="mail-item-marks">
                  <span v-if="isDraft(item)" class="badge badge-admin">draft</span>
                  <span v-if="item.hasAttachment" class="badge badge-plain">📎</span>
                </span>
              </button>
            </li>
          </ul>
          <div v-if="emails.length < emailsTotal" class="load-more">
            <button class="btn btn-small" type="button" @click="loadEmails(true)">{{ t('comments.loadMore') }}</button>
          </div>
        </section>

        <section class="panel mail-reader">
          <p v-if="emailLoading" class="muted small">{{ t('common.loading') }}</p>
          <p v-else-if="!selected" class="muted small mail-empty">{{ t('mail.selectMail') }}</p>
          <template v-else>
            <div class="mail-reader-head">
              <h2>{{ selected.subject || '(no subject)' }}</h2>
              <dl class="kv mail-meta">
                <dt>{{ t('mail.from') }}</dt><dd>{{ addressText(selected.from) }}</dd>
                <dt>{{ t('mail.to') }}</dt><dd>{{ addressText(selected.to) }}</dd>
                <template v-if="selected.cc && selected.cc.length"><dt>{{ t('mail.cc') }}</dt><dd>{{ addressText(selected.cc) }}</dd></template>
                <dt>{{ t('common.time') }}</dt><dd>{{ formatDateTime(selected.receivedAt) }}</dd>
              </dl>
            </div>
            <div class="moderation-actions mail-actions">
              <button class="btn btn-small btn-primary" type="button" @click="openComposer('reply', selected)">{{ t('mail.reply') }}</button>
              <button class="btn btn-small" type="button" @click="openComposer('replyAll', selected)">{{ t('mail.replyAll') }}</button>
              <button class="btn btn-small" type="button" @click="openComposer('forward', selected)">{{ t('mail.forward') }}</button>
              <button v-if="isDraft(selected)" class="btn btn-small" type="button" @click="openComposer('draft', selected)">{{ t('mail.editDraft') }}</button>
              <button class="btn btn-small" type="button" @click="emailAction('unread')">{{ t('mail.markUnread') }}</button>
              <select v-model="moveTarget" class="input input-small">
                <option value="">{{ t('mail.moveTo') }}</option>
                <option v-for="mb in mailboxes.filter((m) => m.id !== activeMailboxId)" :key="mb.id" :value="mb.id">{{ mb.name || roleLabel(mb.role) }}</option>
              </select>
              <button class="btn btn-small" type="button" :disabled="!moveTarget" @click="moveSelected">→</button>
              <button class="btn btn-small" type="button" @click="emailAction('spam')">{{ t('mail.spam') }}</button>
              <button v-if="activeRole === 'trash'" class="btn btn-small btn-danger" type="button" @click="emailAction('delete')">{{ t('mail.deleteForever') }}</button>
              <button v-else class="btn btn-small btn-danger" type="button" @click="emailAction('trash')">{{ t('mail.trash') }}</button>
            </div>
            <div v-if="selected.attachments && selected.attachments.length" class="mail-attachments">
              <strong class="small">{{ t('mail.attachments') }}</strong>
              <ul class="mini-list">
                <li v-for="att in selected.attachments" :key="att.partId || att.blobId">
                  <span>{{ att.name || 'attachment' }}</span>
                  <span class="muted small"> ({{ att.contentType || 'file' }})</span>
                  <button class="btn btn-small" type="button" @click="downloadAttachment(att)">{{ t('common.download') }}</button>
                </li>
              </ul>
            </div>
            <p class="muted small">{{ t('mail.remoteImagesBlocked') }}</p>
            <div class="mail-body" v-html="selected.html"></div>
          </template>
        </section>
      </div>

      <!-- Composer modal -->
      <div v-if="composer.open" class="modal-backdrop" @click.self="closeComposer">
        <div class="modal-card" role="dialog" aria-modal="true">
          <div class="panel-head">
            <h2>{{ composer.title }}</h2>
            <button class="btn btn-small" type="button" @click="closeComposer">{{ t('mail.discard') }}</button>
          </div>
          <div class="form-grid">
            <label class="field">
              <span>{{ t('mail.from') }}</span>
              <select class="input" :value="composer.fromIdentityId" @change="setFrom($event.target.value)">
                <option v-for="identity in identities" :key="identity.id" :value="identity.id">{{ identity.name }} &lt;{{ identity.email }}&gt;</option>
              </select>
            </label>
            <label class="field">
              <span>{{ t('mail.to') }}</span>
              <input v-model="composer.to" class="input" type="text" placeholder="name@example.com" />
            </label>
            <label class="field">
              <span>{{ t('mail.cc') }}</span>
              <input v-model="composer.cc" class="input" type="text" />
            </label>
            <label class="field">
              <span>{{ t('mail.bcc') }}</span>
              <input v-model="composer.bcc" class="input" type="text" />
            </label>
          </div>
          <label class="field">
            <span>{{ t('mail.subject') }}</span>
            <input v-model="composer.subject" class="input" type="text" maxlength="300" />
          </label>
          <div class="form-grid">
            <label class="field">
              <span>{{ t('mail.template') }}</span>
              <select v-model="composer.templateId" class="input">
                <option value="">{{ t('mail.noTemplate') }}</option>
                <option v-for="tpl in templates" :key="tpl.id" :value="String(tpl.id)">{{ tpl.name }} · {{ tpl.locale }}</option>
              </select>
            </label>
            <template v-if="composer.templateId">
              <label class="field">
                <span>{{ t('mail.varRecipient') }}</span>
                <input v-model="composer.vars.recipient_name" class="input" type="text" />
              </label>
              <label class="field">
                <span>{{ t('mail.varActionLabel') }}</span>
                <input v-model="composer.vars.action_label" class="input" type="text" />
              </label>
              <label class="field">
                <span>{{ t('mail.varActionUrl') }}</span>
                <input v-model="composer.vars.action_url" class="input" type="url" placeholder="https://www.billw.top/" />
              </label>
              <label class="field field-wide">
                <span>{{ t('mail.varMessage') }}</span>
                <textarea v-model="composer.vars.message" class="input textarea" rows="2"></textarea>
              </label>
            </template>
          </div>
          <label class="field">
            <span>{{ t('mail.body') }} <em class="muted">· {{ t('mail.sendPlainHint') }}</em></span>
            <textarea v-model="composer.text" class="input textarea" rows="9"></textarea>
          </label>
          <div class="inline-form">
            <input type="file" multiple @change="addComposerFiles" />
            <span class="muted small">{{ t('mail.attachmentsHint') }}</span>
          </div>
          <ul v-if="composer.attachments.length" class="mini-list">
            <li v-for="(att, idx) in composer.attachments" :key="idx">
              <span>{{ att.filename }}</span>
              <span class="muted small"> · {{ att.size }} B</span>
              <button class="btn btn-small" type="button" @click="removeComposerAttachment(idx)">{{ t('email.removeAttachment') }}</button>
            </li>
          </ul>
          <div class="moderation-actions">
            <button class="btn btn-primary" type="button" :disabled="composer.sending" @click="sendMail">{{ composer.sending ? t('mail.sending') : t('mail.send') }}</button>
            <button class="btn" type="button" :disabled="composer.savingDraft" @click="saveDraft">{{ composer.savingDraft ? t('common.sending') : t('mail.saveDraft') }}</button>
            <button class="btn" type="button" @click="closeComposer">{{ t('common.cancel') }}</button>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
