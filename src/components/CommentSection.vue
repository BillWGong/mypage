<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import CommentComposer from './CommentComposer.vue'
import { fetchComments, getPublicConfig, reportComment } from '../lib/insights'
import { formatCommentTime, formatCount, t } from '../lib/i18n'

const props = defineProps({
  articleId: { type: String, required: true },
  language: { type: String, required: true },
})

const config = ref(null)
const configState = ref('loading')
const items = ref([])
const total = ref(0)
const nextCursor = ref(null)
const hasMore = ref(false)
const listState = ref('loading')
const loadingMore = ref(false)
const loadMoreError = ref(false)
const replyTarget = ref(null)
const reported = ref({})
const reportBusy = ref({})
const reportError = ref({})

const commentsOpen = computed(() => configState.value === 'ready' && Boolean(config.value?.commentsEnabled))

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
    const page = await fetchComments(props.articleId)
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
    const page = await fetchComments(props.articleId, nextCursor.value)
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

function openReply(root, target) {
  replyTarget.value = { rootId: root.id, id: target.id, name: target.nickname || '' }
}

function openReplyOnReply(root, reply) {
  openReply(root, reply)
}

function closeReply() {
  replyTarget.value = null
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

function reset() {
  items.value = []
  total.value = 0
  nextCursor.value = null
  hasMore.value = false
  replyTarget.value = null
  reported.value = {}
  reportBusy.value = {}
  reportError.value = {}
}

function reload() {
  reset()
  loadConfig()
  loadList()
}

onMounted(reload)
watch(() => props.articleId, reload)
</script>

<template>
  <section class="engagement-section comment-section" :aria-label="t(language, 'comments.title')">
    <h2 class="engagement-title">
      {{ t(language, 'comments.title') }}
      <span v-if="listState === 'ready'" class="engagement-count">· {{ formatCount(total, language) }}</span>
    </h2>

    <p v-if="listState === 'loading'" class="form-note">{{ t(language, 'comments.loading') }}</p>
    <div v-else-if="listState === 'error'" class="engagement-error">
      <p>{{ t(language, 'comments.error') }}</p>
      <button class="text-btn strong" type="button" @click="loadList">{{ t(language, 'comments.retry') }}</button>
    </div>
    <p v-else-if="!items.length" class="form-note">{{ t(language, 'comments.empty') }}</p>
    <ol v-else class="comment-list">
      <li v-for="item in items" :key="item.id" class="comment">
        <div class="comment-meta">
          <strong class="comment-name">{{ nameOf(item) }}</strong>
          <span v-if="item.isAdmin" class="badge-author">{{ t(language, 'comments.author') }}</span>
          <time class="comment-time" :datetime="new Date(item.createdAt * 1000).toISOString()">{{ formatCommentTime(item.createdAt, language) }}</time>
        </div>
        <div class="comment-body" v-html="item.bodyHtml"></div>
        <div class="comment-actions">
          <button v-if="commentsOpen && !item.isAdmin" class="text-btn" type="button" @click="openReply(item, item)">{{ t(language, 'comments.reply') }}</button>
          <button
            v-if="!item.isAdmin && !reported[item.id]"
            class="text-btn"
            type="button"
            :disabled="reportBusy[item.id]"
            @click="report(item)"
          >{{ t(language, 'comments.report') }}</button>
          <span v-if="reported[item.id]" class="form-note">{{ t(language, 'comments.reported') }}</span>
          <span v-if="reportError[item.id]" class="inline-error" role="alert">{{ t(language, 'comments.reportError') }}</span>
        </div>

        <ul v-if="item.replies && item.replies.length" class="comment-replies">
          <li v-for="reply in item.replies" :key="reply.id" class="comment comment-reply">
            <div class="comment-meta">
              <strong class="comment-name">{{ nameOf(reply) }}</strong>
              <span v-if="reply.isAdmin" class="badge-author">{{ t(language, 'comments.author') }}</span>
              <span v-if="reply.replyToId && reply.replyToId !== item.id" class="comment-reply-to">
                {{ t(language, 'comments.replyingTo', { name: reply.replyToName || anonymous() }) }}
              </span>
              <time class="comment-time" :datetime="new Date(reply.createdAt * 1000).toISOString()">{{ formatCommentTime(reply.createdAt, language) }}</time>
            </div>
            <div class="comment-body" v-html="reply.bodyHtml"></div>
            <div class="comment-actions">
              <button v-if="commentsOpen && !reply.isAdmin" class="text-btn" type="button" @click="openReplyOnReply(item, reply)">{{ t(language, 'comments.reply') }}</button>
              <button
                v-if="!reply.isAdmin && !reported[reply.id]"
                class="text-btn"
                type="button"
                :disabled="reportBusy[reply.id]"
                @click="report(reply)"
              >{{ t(language, 'comments.report') }}</button>
              <span v-if="reported[reply.id]" class="form-note">{{ t(language, 'comments.reported') }}</span>
              <span v-if="reportError[reply.id]" class="inline-error" role="alert">{{ t(language, 'comments.reportError') }}</span>
            </div>
          </li>
        </ul>

        <CommentComposer
          v-if="replyTarget && replyTarget.rootId === item.id"
          :language="language"
          kind="article"
          :article-id="articleId"
          :parent-id="replyTarget.id"
          :reply-to-name="replyTarget.name"
          :site-key="config?.turnstileSiteKey || ''"
          @cancel="closeReply"
        />
      </li>
    </ol>

    <div v-if="hasMore" class="load-more">
      <button class="text-btn strong" type="button" :disabled="loadingMore" @click="loadMore">
        {{ loadingMore ? t(language, 'comments.loading') : t(language, 'comments.loadMore') }}
      </button>
      <span v-if="loadMoreError" class="inline-error" role="alert">{{ t(language, 'comments.error') }}</span>
    </div>

    <div class="comment-compose">
      <p v-if="configState === 'loading'" class="form-note">{{ t(language, 'comments.loading') }}</p>
      <div v-else-if="configState === 'error'" class="engagement-error">
        <p>{{ t(language, 'comments.offline') }}</p>
        <button class="text-btn strong" type="button" @click="loadConfig">{{ t(language, 'comments.retry') }}</button>
      </div>
      <p v-else-if="!commentsOpen" class="form-note">{{ t(language, 'comments.closed') }}</p>
      <CommentComposer
        v-else
        :language="language"
        kind="article"
        :article-id="articleId"
        :site-key="config.turnstileSiteKey || ''"
      />
    </div>
  </section>
</template>
