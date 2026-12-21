<script setup>
import { onMounted, ref } from 'vue'
import { api } from '../api'
import { t } from '../i18n'
import { formatDateTime } from '../format'

const verified = ref([])
const history = ref([])
const note = ref('')
const loading = ref(true)
const error = ref(false)
const busyId = ref(null)
const actionError = ref('')

async function load() {
  loading.value = true
  error.value = false
  try {
    const [v, h] = await Promise.all([
      api('/api/visitors?filter=verified&limit=100'),
      api('/api/verifications?limit=100'),
    ])
    verified.value = v.items || []
    history.value = h.items || []
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

async function revoke(item) {
  if (busyId.value) return
  busyId.value = item.id
  actionError.value = ''
  try {
    await api(`/api/visitors/${item.id}/verification`, { method: 'POST', body: { verified: false, note: note.value.trim() } })
    note.value = ''
    await load()
  } catch {
    actionError.value = t('visitors.errAction')
  } finally {
    busyId.value = null
  }
}

async function grant(item) {
  if (busyId.value) return
  busyId.value = item.id
  actionError.value = ''
  try {
    await api(`/api/visitors/${item.id}/verification`, { method: 'POST', body: { verified: true, note: note.value.trim() } })
    note.value = ''
    await load()
  } catch {
    actionError.value = t('visitors.errAction')
  } finally {
    busyId.value = null
  }
}

onMounted(load)
</script>

<template>
  <div>
    <div class="view-head">
      <div>
        <p class="eyebrow">Identity</p>
        <h1>{{ t('verification.title') }}</h1>
      </div>
      <button class="btn" type="button" @click="load">{{ t('common.refresh') }}</button>
    </div>

    <p class="note">{{ t('verification.intro') }}</p>
    <p v-if="actionError" class="form-error" role="alert">{{ actionError }}</p>

    <p v-if="loading" class="state-box">{{ t('common.loading') }}</p>
    <div v-else-if="error" class="state-box">
      <p>{{ t('common.error') }}</p>
      <button class="btn" type="button" @click="load">{{ t('common.retry') }}</button>
    </div>
    <template v-else>
      <section class="panel">
        <div class="panel-head">
          <h2>{{ t('verification.grantedList') }}</h2>
          <input v-model="note" class="input note-input" type="text" maxlength="500" :placeholder="t('verification.notePlaceholder')" />
        </div>
        <div class="table-wrap">
          <table class="table">
            <thead>
              <tr>
                <th>{{ t('visitors.colVisitor') }}</th>
                <th>{{ t('common.email') }}</th>
                <th>{{ t('verification.target') }} ID</th>
                <th>{{ t('visitors.manualVerified') }}</th>
                <th>{{ t('common.actions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="item in verified" :key="item.id">
                <td>
                  <span class="visitor-cell">
                    <img class="admin-avatar" :src="item.avatarUrl" alt="" width="26" height="26" />
                    <span class="cell-title">{{ item.displayName }}</span>
                  </span>
                </td>
                <td class="small">{{ item.email }}</td>
                <td class="small mono">{{ item.id }}</td>
                <td class="small">{{ formatDateTime(item.verifiedAt) }} · {{ item.verifiedBy || '—' }}</td>
                <td><button class="btn btn-small btn-danger" type="button" :disabled="busyId === item.id" @click="revoke(item)">{{ t('verification.actionRevoke') }}</button></td>
              </tr>
              <tr v-if="!verified.length"><td colspan="5" class="empty-state">{{ t('common.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
      </section>

      <section class="panel">
        <div class="panel-head">
          <h2>{{ t('verification.history') }}</h2>
          <span class="muted small">{{ history.length }}</span>
        </div>
        <div class="table-wrap">
          <table class="table">
            <thead>
              <tr>
                <th>{{ t('common.time') }}</th>
                <th>{{ t('common.actions') }}</th>
                <th>{{ t('verification.target') }}</th>
                <th>{{ t('verification.operator') }}</th>
                <th>{{ t('common.note') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="h in history" :key="h.id">
                <td class="small muted">{{ formatDateTime(h.createdAt) }}</td>
                <td><span class="badge" :class="h.action === 'grant' ? 'badge-verified' : 'badge-rejected'">{{ t(`verification.action${h.action === 'grant' ? 'Grant' : 'Revoke'}`) }}</span></td>
                <td>
                  <span class="cell-title">{{ h.displayName || '—' }}</span>
                  <span class="cell-sub">{{ h.email || h.visitorId }}</span>
                </td>
                <td class="small">{{ h.adminUser }}</td>
                <td class="small">{{ h.note || '—' }}</td>
              </tr>
              <tr v-if="!history.length"><td colspan="5" class="empty-state">{{ t('verification.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
  </div>
</template>
