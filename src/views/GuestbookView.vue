<script setup>
import { computed, onMounted, ref, watch, watchEffect } from 'vue'
import CommentComposer from '../components/CommentComposer.vue'
import { fetchGuestbook, getPublicConfig, reportComment } from '../lib/insights'
import { applyHead, guestbookHead } from '../lib/head'
import { formatCommentTime, formatCount, t } from '../lib/i18n'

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

const writesOpen = computed(() => configState.value === 'ready' && Boolean(config.value?.guestbookEnabled))

function anonymous() {
  return t(props.language, 'comments.anonymous')
}

function nameOf(item) {
  return item.nickname || anonymous()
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
  loadConfig()
  loadList()
}

onMounted(reload)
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
          <div class="comment-meta">
            <strong class="comment-name">{{ nameOf(item) }}</strong>
            <time class="comment-time" :datetime="new Date(item.createdAt * 1000).toISOString()">{{ formatCommentTime(item.createdAt, language) }}</time>
          </div>
          <div class="comment-body" v-html="item.bodyHtml"></div>
          <div class="comment-actions">
            <button v-if="!reported[item.id]" class="text-btn" type="button" :disabled="reportBusy[item.id]" @click="report(item)">{{ t(language, 'comments.report') }}</button>
            <span v-if="reported[item.id]" class="form-note">{{ t(language, 'comments.reported') }}</span>
            <span v-if="reportError[item.id]" class="inline-error" role="alert">{{ t(language, 'comments.reportError') }}</span>
          </div>
          <ul v-if="item.replies && item.replies.length" class="comment-replies">
            <li v-for="reply in item.replies" :key="reply.id" class="comment comment-reply">
              <div class="comment-meta">
                <strong class="comment-name">{{ nameOf(reply) }}</strong>
                <span v-if="reply.isAdmin" class="badge-author">{{ t(language, 'comments.author') }}</span>
                <time class="comment-time" :datetime="new Date(reply.createdAt * 1000).toISOString()">{{ formatCommentTime(reply.createdAt, language) }}</time>
              </div>
              <div class="comment-body" v-html="reply.bodyHtml"></div>
            </li>
          </ul>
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
