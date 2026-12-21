<script setup>
import { computed, onMounted, ref, watch, watchEffect } from 'vue'
import CommentComposer from '../components/CommentComposer.vue'
import CommentRow from '../components/CommentRow.vue'
import { identity, loadIdentity } from '../lib/identity'
import { fetchGuestbook, getPublicConfig, reportComment } from '../lib/insights'
import { applyHead, guestbookHead } from '../lib/head'
import { formatCount, t } from '../lib/i18n'

const props = defineProps({
  language: { type: String, required: true },
})

watchEffect(() => applyHead(guestbookHead(props.language)))

const otherPath = computed(() => (props.language === 'zh' ? '/guestbook' : '/guestbook/zh'))
const config = ref(null)
const configState = ref('loading')
const items = ref([])
const total = ref(0)
const nextCursor = ref(null)
const hasMore = ref(false)
const listState = ref('loading')
const loadingMore = ref(false)
const loadMoreError = ref(false)
const reported = ref({})
const reportBusy = ref({})
const reportError = ref({})
const replyTarget = ref(null)

const writesOpen = computed(() => configState.value === 'ready' && Boolean(config.value?.guestbookEnabled))
const ownerMode = computed(() => identity.owner)

function nameOf(item) {
  return item.nickname || t(props.language, 'comments.anonymous')
}

async function loadConfig() {
  configState.value = 'loading'
  try {
    config.value = await getPublicConfig()
    configState.value = 'ready'
  } catch {
    configState.value = 'error'
  }
}

async function loadList() {
  listState.value = 'loading'
  loadMoreError.value = false
  try {
    const page = await fetchGuestbook()
    items.value = page.items || []
    total.value = Number(page.total) || 0
    nextCursor.value = page.nextCursor ?? null
    hasMore.value = Boolean(page.hasMore)
    listState.value = 'ready'
  } catch {
    listState.value = 'error'
  }
}

async function refreshList() {
  try {
    const page = await fetchGuestbook()
    items.value = page.items || []
    total.value = Number(page.total) || 0
    nextCursor.value = page.nextCursor ?? null
    hasMore.value = Boolean(page.hasMore)
  } catch {}
}

async function loadMore() {
  if (loadingMore.value || !nextCursor.value) return
  loadingMore.value = true
  loadMoreError.value = false
  try {
    const page = await fetchGuestbook(nextCursor.value)
    items.value = [...items.value, ...(page.items || [])]
    total.value = Number(page.total) || total.value
    nextCursor.value = page.nextCursor ?? null
    hasMore.value = Boolean(page.hasMore)
  } catch {
    loadMoreError.value = true
  } finally {
    loadingMore.value = false
  }
}

function openReply(item) {
  replyTarget.value = replyTarget.value === item.id ? null : { id: item.id, name: item.nickname || '' }
}

async function onReplySubmitted() {
  replyTarget.value = null
  await refreshList()
}

async function report(item) {
  if (reported.value[item.id] || reportBusy.value[item.id]) return
  reportBusy.value = { ...reportBusy.value, [item.id]: true }
  reportError.value = { ...reportError.value, [item.id]: false }
  try {
    await reportComment(item.id, 'other')
    reported.value = { ...reported.value, [item.id]: true }
  } catch {
    reportError.value = { ...reportError.value, [item.id]: true }
  } finally {
    reportBusy.value = { ...reportBusy.value, [item.id]: false }
  }
}

function reload() {
  items.value = []
  total.value = 0
  nextCursor.value = null
  hasMore.value = false
  reported.value = {}
  reportBusy.value = {}
  reportError.value = {}
  replyTarget.value = null
  loadConfig()
  loadList()
}

onMounted(() => {
  loadIdentity()
  reload()
})
watch(() => props.language, reload)
</script>

<template>
  <div class="guestbook-page">
    <header class="essays-head">
      <p class="eyebrow">{{ t(language, 'guestbook.eyebrow') }}</p>
      <h1>{{ t(language, 'guestbook.title') }}</h1>
      <p class="essays-intro">{{ t(language, 'guestbook.intro') }}</p>
      <p class="essays-feed">
        <RouterLink :to="otherPath" :lang="language === 'zh' ? 'en' : 'zh-CN'">{{ t(language, 'guestbook.langSwitch') }}</RouterLink>
      </p>
    </header>

    <section class="guestbook-compose" aria-label="Guestbook form">
      <p v-if="configState === 'loading'" class="form-note">{{ t(language, 'comments.loading') }}</p>
      <div v-else-if="configState === 'error'" class="engagement-error">
        <p>{{ t(language, 'guestbook.error') }}</p>
        <button class="text-btn strong" type="button" @click="loadConfig">{{ t(language, 'comments.retry') }}</button>
      </div>
      <p v-else-if="!writesOpen" class="form-note">{{ t(language, 'guestbook.closed') }}</p>
      <CommentComposer
        v-else
        :language="language"
        kind="guestbook"
        :site-key="config.turnstileSiteKey || ''"
        :legacy="config.visitorIdentity === false"
        @submitted="refreshList"
      />
    </section>

    <section class="guestbook-list" aria-label="Guestbook messages">
      <h2 class="engagement-title">
        {{ t(language, 'guestbook.title') }}
        <span v-if="listState === 'ready'" class="engagement-count">· {{ formatCount(total, language) }}</span>
      </h2>
      <p v-if="listState === 'loading'" class="form-note">{{ t(language, 'comments.loading') }}</p>
      <div v-else-if="listState === 'error'" class="engagement-error">
        <p>{{ t(language, 'guestbook.error') }}</p>
        <button class="text-btn strong" type="button" @click="loadList">{{ t(language, 'comments.retry') }}</button>
      </div>
      <p v-else-if="!items.length" class="form-note">{{ t(language, 'guestbook.empty') }}</p>
      <ol v-else class="comment-list">
        <li v-for="item in items" :key="item.id" class="comment guestbook-item">
          <CommentRow
            :item="item"
            :language="language"
            :root-id="item.id"
            depth="root"
            :can-reply="ownerMode && writesOpen"
            :can-pin="true"
            :can-report="!item.owner"
            :show-likes="Boolean(config?.visitorIdentity)"
            :reported="Boolean(reported[item.id])"
            :report-busy="Boolean(reportBusy[item.id])"
            :report-error="Boolean(reportError[item.id])"
            @reply="openReply(item)"
            @report="report(item)"
            @changed="refreshList"
          />
          <ul v-if="item.replies && item.replies.length" class="comment-replies">
            <li v-for="reply in item.replies" :key="reply.id" class="comment comment-reply">
              <CommentRow
                :item="reply"
                :language="language"
                :root-id="item.id"
                depth="reply"
                :can-report="!reply.owner"
                :show-likes="Boolean(config?.visitorIdentity)"
                :reported="Boolean(reported[reply.id])"
                :report-busy="Boolean(reportBusy[reply.id])"
                :report-error="Boolean(reportError[reply.id])"
                @report="report(reply)"
                @changed="refreshList"
              />
            </li>
          </ul>
          <CommentComposer
            v-if="ownerMode && replyTarget && replyTarget.id === item.id"
            :language="language"
            kind="guestbook"
            :parent-id="item.id"
            :reply-to-name="replyTarget.name"
            @cancel="replyTarget = null"
            @submitted="onReplySubmitted"
          />
        </li>
      </ol>
      <div v-if="hasMore" class="load-more">
        <button class="text-btn strong" type="button" :disabled="loadingMore" @click="loadMore">
          {{ loadingMore ? t(language, 'comments.loading') : t(language, 'comments.loadMore') }}
        </button>
        <span v-if="loadMoreError" class="inline-error" role="alert">{{ t(language, 'comments.error') }}</span>
      </div>
    </section>
  </div>
</template>
