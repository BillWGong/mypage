<script setup>
import { computed, onMounted, reactive, ref, watchEffect } from 'vue'
import { clearOwner, identity, loadIdentity, setVisitor, visitorAvatarUrl } from '../lib/identity'
import {
  deleteVisitorAccount,
  exportVisitorData,
  logoutOwner,
  logoutVisitor,
  requestVerification,
  resolveApiUrl,
  updateVisitorProfile,
} from '../lib/insights'
import { accountHead, applyHead } from '../lib/head'
import { formatDate, t } from '../lib/i18n'

const EMAIL_RE = /^[^\s@<>"'`,;:()[\]]+@[^\s@<>"'`,;:()[\]]+\.[^\s@<>"'`,;:()[\]]+$/

const props = defineProps({
  language: { type: String, default: 'en' },
})

watchEffect(() => applyHead(accountHead(props.language)))

const loading = ref(true)
const emailInput = ref('')
const nameInput = ref('')
const sending = ref(false)
const sentNote = ref(false)
const authError = ref('')

const editName = ref('')
const savingName = ref(false)
const nameSaved = ref(false)

const prefs = reactive({ replies: false, likes: false, moderation: false, account: false, allPaused: false })
const gravatarEnabled = ref(true)
const savingPrefs = ref(false)
const prefsSaved = ref(false)

const busyAction = ref('')
const actionNote = ref('')
const deleteConfirm = ref(false)

const otherPath = computed(() => (props.language === 'zh' ? '/account' : '/account/zh'))
const visitor = computed(() => identity.visitor)
const ownerMode = computed(() => identity.owner)

function syncFromVisitor() {
  const v = identity.visitor
  if (!v) return
  editName.value = v.displayName || ''
  prefs.replies = Boolean(v.prefs?.replies)
  prefs.likes = Boolean(v.prefs?.likes)
  prefs.moderation = Boolean(v.prefs?.moderation)
  prefs.account = Boolean(v.prefs?.account)
  prefs.allPaused = Boolean(v.prefs?.allPaused)
  gravatarEnabled.value = v.gravatarEnabled !== false
}

onMounted(async () => {
  await loadIdentity(true)
  syncFromVisitor()
  loading.value = false
})

async function sendLink() {
  authError.value = ''
  sentNote.value = false
  const email = emailInput.value.trim()
  if (!EMAIL_RE.test(email)) {
    authError.value = t(props.language, 'account.emailRequired')
    return
  }
  sending.value = true
  try {
    await requestVerification(email, { displayName: nameInput.value.trim(), locale: props.language })
    sentNote.value = true
  } catch {
    authError.value = t(props.language, 'account.error')
  } finally {
    sending.value = false
  }
}

async function saveName() {
  if (savingName.value || !editName.value.trim()) return
  savingName.value = true
  nameSaved.value = false
  try {
    const data = await updateVisitorProfile({ displayName: editName.value.trim() })
    setVisitor(data.visitor)
    syncFromVisitor()
    nameSaved.value = true
  } catch {
    actionNote.value = t(props.language, 'account.error')
  } finally {
    savingName.value = false
  }
}

async function savePrefs() {
  if (savingPrefs.value) return
  savingPrefs.value = true
  prefsSaved.value = false
  try {
    const data = await updateVisitorProfile({
      notify: { ...prefs },
      gravatarEnabled: gravatarEnabled.value,
    })
    setVisitor(data.visitor)
    syncFromVisitor()
    prefsSaved.value = true
  } catch {
    actionNote.value = t(props.language, 'account.error')
  } finally {
    savingPrefs.value = false
  }
}

async function exportData() {
  if (busyAction.value) return
  busyAction.value = 'export'
  actionNote.value = ''
  try {
    const data = await exportVisitorData()
    const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = 'billw-visitor-data.json'
    document.body.appendChild(link)
    link.click()
    link.remove()
    URL.revokeObjectURL(url)
  } catch {
    actionNote.value = t(props.language, 'account.error')
  } finally {
    busyAction.value = ''
  }
}

async function deleteAccount() {
  if (busyAction.value || !deleteConfirm.value) return
  busyAction.value = 'delete'
  actionNote.value = ''
  try {
    await deleteVisitorAccount()
    setVisitor(null)
    deleteConfirm.value = false
    authError.value = ''
    sentNote.value = false
    actionNote.value = t(props.language, 'account.deleted')
  } catch {
    actionNote.value = t(props.language, 'account.error')
  } finally {
    busyAction.value = ''
  }
}

async function signOut() {
  if (busyAction.value) return
  busyAction.value = 'logout'
  try {
    await logoutVisitor()
  } catch {}
  setVisitor(null)
  busyAction.value = ''
  actionNote.value = ''
}

async function exitOwner() {
  if (busyAction.value) return
  busyAction.value = 'owner'
  try {
    await logoutOwner()
  } catch {}
  clearOwner()
  busyAction.value = ''
}
</script>

<template>
  <div class="account-page">
    <header class="essays-head">
      <p class="eyebrow">{{ t(language, 'account.eyebrow') }}</p>
      <h1>{{ t(language, 'account.title') }}</h1>
      <p class="essays-intro">{{ t(language, 'account.intro') }}</p>
      <p class="essays-feed">
        <RouterLink :to="otherPath" :lang="language === 'zh' ? 'en' : 'zh-CN'">{{ t(language, 'account.langSwitch') }}</RouterLink>
      </p>
    </header>

    <div v-if="ownerMode" class="identity-card owner-banner">
      <div class="owner-card-head">
        <img class="user-avatar" :src="resolveApiUrl(identity.ownerProfile.avatarUrl)" alt="" width="36" height="36" />
        <div>
          <p><strong>{{ t(language, 'account.ownerBanner') }}</strong></p>
          <p class="form-note">{{ t(language, 'account.ownerBannerBody') }}</p>
        </div>
      </div>
      <div class="identity-actions">
        <button class="text-btn strong" type="button" :disabled="busyAction === 'owner'" @click="exitOwner">{{ t(language, 'account.exitOwner') }}</button>
      </div>
    </div>

    <p v-if="loading" class="form-note">{{ t(language, 'comments.loading') }}</p>

    <!-- Signed out -->
    <section v-else-if="!visitor" class="identity-card">
      <h2>{{ t(language, 'account.signedOutTitle') }}</h2>
      <p>{{ t(language, 'account.signedOutBody') }}</p>
      <form class="account-form" @submit.prevent="sendLink">
        <label class="field-block">
          <span>{{ t(language, 'account.emailLabel') }}</span>
          <input v-model="emailInput" class="text-input" type="email" autocomplete="email" inputmode="email" maxlength="254" :placeholder="t(language, 'account.emailPlaceholder')" required />
        </label>
        <label class="field-block">
          <span>{{ t(language, 'account.nameLabel') }}</span>
          <input v-model="nameInput" class="text-input" type="text" autocomplete="nickname" maxlength="24" :placeholder="t(language, 'account.namePlaceholder')" />
        </label>
        <div class="composer-actions">
          <button class="submit-button" type="submit" :disabled="sending">{{ sending ? t(language, 'account.sending') : t(language, 'account.sendLink') }}</button>
        </div>
      </form>
      <p v-if="sentNote" class="form-success" role="status">{{ t(language, 'account.sentNote') }}</p>
      <p v-if="authError" class="inline-error" role="alert">{{ authError }}</p>
      <p v-if="actionNote" class="form-note" role="status">{{ actionNote }}</p>
    </section>

    <!-- Signed in -->
    <template v-else>
      <section class="identity-card">
        <div class="account-profile-head">
          <img class="user-avatar" :src="visitorAvatarUrl(visitor)" alt="" width="52" height="52" />
          <div>
            <h2 class="account-name">{{ visitor.displayName }}</h2>
            <p class="account-badges">
              <span class="badge-state" :class="{ ok: visitor.emailVerified }">{{ visitor.emailVerified ? t(language, 'account.emailVerified') : t(language, 'account.emailNotVerified') }}</span>
              <span v-if="visitor.verified" class="badge-verified-text">
                <svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true">
                  <path d="M12 1.8l2.5 2.1 3.2-.4 1.1 3 2.9 1.4-.9 3.1 1.6 2.8-2.4 2.1-.1 3.2-3.2.4-1.9 2.6-2.8-1.1-2.8 1.1-1.9-2.6-3.2-.4-.1-3.2-2.4-2.1L3.2 12l-.9-3.1 2.9-1.4 1.1-3 3.2.4L12 1.8z" fill="#2f6fed" />
                  <path d="M8.1 12.2l2.7 2.7 5.1-5.2" fill="none" stroke="#fff" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
                {{ t(language, 'account.manuallyVerified') }}
              </span>
            </p>
            <p class="form-note">{{ t(language, 'account.memberSince', { date: formatDate(visitor.createdAt, language) }) }}</p>
          </div>
        </div>
        <p class="form-note account-badge-note">{{ t(language, 'account.notManuallyVerified') }}</p>

        <form class="account-form account-inline-form" @submit.prevent="saveName">
          <label class="field-block">
            <span>{{ t(language, 'account.displayName') }}</span>
            <input v-model="editName" class="text-input" type="text" maxlength="24" autocomplete="nickname" />
          </label>
          <button class="submit-button" type="submit" :disabled="savingName || !editName.trim()">{{ savingName ? t(language, 'comments.submitting') : t(language, 'account.save') }}</button>
          <span v-if="nameSaved" class="form-success" role="status">{{ t(language, 'account.saved') }}</span>
        </form>
      </section>

      <section class="identity-card">
        <h2>{{ t(language, 'account.preferences') }}</h2>
        <p class="form-note">{{ t(language, 'account.prefsNote') }}</p>
        <form class="account-form" @submit.prevent="savePrefs">
          <div class="notify-grid account-prefs-grid">
            <label class="check-row"><input v-model="prefs.replies" type="checkbox" /><span>{{ t(language, 'account.notifyReplies') }}</span></label>
            <label class="check-row"><input v-model="prefs.likes" type="checkbox" /><span>{{ t(language, 'account.notifyLikes') }}</span></label>
            <label class="check-row"><input v-model="prefs.moderation" type="checkbox" /><span>{{ t(language, 'account.notifyModeration') }}</span></label>
            <label class="check-row"><input v-model="prefs.account" type="checkbox" /><span>{{ t(language, 'account.notifyAccount') }}</span></label>
            <label class="check-row check-row-strong"><input v-model="prefs.allPaused" type="checkbox" /><span>{{ t(language, 'account.notifyPaused') }}</span></label>
            <label class="check-row"><input v-model="gravatarEnabled" type="checkbox" /><span>{{ t(language, 'account.gravatar') }}</span></label>
          </div>
          <p class="form-note">{{ t(language, 'account.gravatarNote') }}</p>
          <div class="composer-actions">
            <button class="submit-button" type="submit" :disabled="savingPrefs">{{ savingPrefs ? t(language, 'comments.submitting') : t(language, 'account.savePrefs') }}</button>
            <span v-if="prefsSaved" class="form-success" role="status">{{ t(language, 'account.saved') }}</span>
          </div>
        </form>
      </section>

      <section class="identity-card">
        <h2>{{ t(language, 'account.eyebrow') }}</h2>
        <p class="form-note">{{ t(language, 'account.deleteNote') }}</p>
        <div class="identity-actions">
          <button class="text-btn strong" type="button" :disabled="Boolean(busyAction)" @click="exportData">{{ busyAction === 'export' ? t(language, 'account.exporting') : t(language, 'account.exportData') }}</button>
          <button class="text-btn" type="button" :disabled="Boolean(busyAction)" @click="signOut">{{ busyAction === 'logout' ? t(language, 'account.loggingOut') : t(language, 'account.logout') }}</button>
        </div>
        <div class="account-danger">
          <label class="check-row"><input v-model="deleteConfirm" type="checkbox" /><span>{{ t(language, 'account.deleteConfirm') }}</span></label>
          <button class="text-btn danger" type="button" :disabled="!deleteConfirm || Boolean(busyAction)" @click="deleteAccount">{{ busyAction === 'delete' ? t(language, 'account.deleting') : t(language, 'account.deleteAccount') }}</button>
        </div>
        <p v-if="actionNote" class="form-note" role="status">{{ actionNote }}</p>
      </section>
    </template>
  </div>
</template>
