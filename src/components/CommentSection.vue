<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import CommentComposer from './CommentComposer.vue'
import CommentRow from './CommentRow.vue'
import { loadIdentity } from '../lib/identity'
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

async function refreshList() {
  try {
    const page = await fetchComments(props.articleId)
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

function closeReply() {
  replyTarget.value = null
}

async function onReplySubmitted() {
  replyTarget.value = null
  await refreshList()
}

async function onRootSubmitted() {
  await loadList()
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

onMounted(() => {
  loadIdentity()
  reload()
})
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
        <CommentRow
          :item="item"
          :language="language"
          :root-id="item.id"
          depth="root"
          :can-reply="commentsOpen"
          :can-pin="true"
          :can-report="!item.owner"
          :show-likes="Boolean(config?.visitorIdentity)"
          :reported="Boolean(reported[item.id])"
          :report-busy="Boolean(reportBusy[item.id])"
          :report-error="Boolean(reportError[item.id])"
          @reply="openReply(item, item)"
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
              :can-reply="commentsOpen"
              :can-report="!reply.owner"
              :show-likes="Boolean(config?.visitorIdentity)"
              :reported="Boolean(reported[reply.id])"
              :report-busy="Boolean(reportBusy[reply.id])"
              :report-error="Boolean(reportError[reply.id])"
              @reply="openReply(item, reply)"
              @report="report(reply)"
              @changed="refreshList"
            />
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
          :legacy="config?.visitorIdentity === false"
          @cancel="closeReply"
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
        :legacy="config.visitorIdentity === false"
        @submitted="onRootSubmitted"
      />
    </div>
  </section>
</template>
