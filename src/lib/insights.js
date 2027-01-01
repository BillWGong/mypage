import { findEssay } from './essays'

const VISITOR_KEY = 'billw-vid'
const OPTOUT_KEY = 'billw-analytics-optout'
const PROD_ORIGINS = ['www.billw.top', 'billw.top']
const STATS_TTL = 30000

export class InsightsError extends Error {
  constructor(status, code, message) {
    super(message || code || 'request_failed')
    this.status = status
    this.code = code || 'request_failed'
  }
}

export function apiBase() {
  const configured = import.meta.env.VITE_API_BASE_URL
  if (configured) return String(configured).replace(/\/$/, '')
  return import.meta.env.DEV ? 'http://127.0.0.1:8790' : 'https://api.billw.top'
}

export function uuid() {
  if (globalThis.crypto?.randomUUID) return globalThis.crypto.randomUUID()
  const bytes = new Uint8Array(16)
  globalThis.crypto.getRandomValues(bytes)
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = [...bytes].map((byte) => byte.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

let memoryVisitorId = null

// Random anonymous visitor identifier. It is never derived from device or
// browser characteristics and can be reset by clearing site data.
export function getVisitorId() {
  try {
    const stored = localStorage.getItem(VISITOR_KEY)
    if (stored && /^[A-Za-z0-9_-]{16,64}$/.test(stored)) return stored
  } catch {}
  if (!memoryVisitorId) memoryVisitorId = uuid()
  const id = memoryVisitorId
  try {
    localStorage.setItem(VISITOR_KEY, id)
  } catch {}
  return id
}

export function isOptedOut() {
  try {
    return localStorage.getItem(OPTOUT_KEY) === '1'
  } catch {
    return false
  }
}

export function setOptedOut(value) {
  try {
    localStorage.setItem(OPTOUT_KEY, value ? '1' : '0')
  } catch {}
}

export function isAnalyticsEnabled() {
  if (!import.meta.env.PROD || typeof window === 'undefined') return false
  if (isOptedOut()) return false
  if (navigator.webdriver) return false
  if (PROD_ORIGINS.includes(window.location.hostname)) return true
  // Local production-build testing only: Vercel previews do not set this.
  return Boolean(import.meta.env.VITE_API_BASE_URL)
}

export async function apiFetch(path, { method = 'GET', body, headers = {}, timeout = 8000, keepalive = false } = {}) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeout)
  const requestHeaders = { Accept: 'application/json', ...headers }
  const init = { method, headers: requestHeaders, signal: controller.signal, keepalive, credentials: 'include' }
  if (body !== undefined) {
    requestHeaders['Content-Type'] = 'application/json'
    init.body = JSON.stringify(body)
  }
  try {
    const response = await fetch(apiBase() + path, init)
    const contentType = response.headers.get('content-type') || ''
    const payload = contentType.includes('application/json') ? await response.json() : null
    if (!response.ok) {
      throw new InsightsError(response.status, payload?.error?.code || 'request_failed', payload?.error?.message || '')
    }
    return payload
  } catch (error) {
    if (error instanceof InsightsError) throw error
    throw new InsightsError(0, error?.name === 'AbortError' ? 'timeout' : 'network_error', '')
  } finally {
    clearTimeout(timer)
  }
}

function visitorHeaders(extra = {}) {
  return { 'X-Visitor-Id': getVisitorId(), ...extra }
}

// ---- Public config & shared stats cache ------------------------------------

let configPromise = null

export function getPublicConfig() {
  if (!configPromise) {
    configPromise = apiFetch('/v1/config').catch((error) => {
      configPromise = null
      throw error
    })
  }
  return configPromise
}

const statsCache = new Map()

export function getArticleStats(articleId) {
  const cached = statsCache.get(articleId)
  if (cached && Date.now() - cached.at < STATS_TTL) return Promise.resolve(cached.data)
  return apiFetch(`/v1/articles/${encodeURIComponent(articleId)}/stats`).then((data) => {
    statsCache.set(articleId, { at: Date.now(), data })
    return data
  })
}

export function patchArticleStats(articleId, patch) {
  const cached = statsCache.get(articleId)
  if (cached) cached.data = { ...cached.data, ...patch }
}

// ---- Interactions ----------------------------------------------------------

export async function fetchLikeState(articleId) {
  const data = await apiFetch(`/v1/articles/${encodeURIComponent(articleId)}/like`, { headers: visitorHeaders() })
  return Boolean(data?.liked)
}

export async function setLike(articleId, action) {
  const data = await apiFetch(`/v1/articles/${encodeURIComponent(articleId)}/like`, {
    method: 'POST',
    headers: visitorHeaders(),
    body: { action },
  })
  patchArticleStats(articleId, { likes: data.likes })
  return { liked: Boolean(data.liked), likes: Number(data.likes) || 0 }
}

export async function fetchComments(articleId, cursor = 0) {
  const query = cursor ? `?cursor=${cursor}&limit=20` : '?limit=20'
  return apiFetch(`/v1/articles/${encodeURIComponent(articleId)}/comments${query}`, { timeout: 8000 })
}

export async function postComment(articleId, payload) {
  return apiFetch(`/v1/articles/${encodeURIComponent(articleId)}/comments`, {
    method: 'POST',
    headers: visitorHeaders(),
    body: payload,
    timeout: 10000,
  })
}

export async function fetchGuestbook(cursor = 0) {
  const query = cursor ? `?cursor=${cursor}&limit=20` : '?limit=20'
  return apiFetch(`/v1/guestbook${query}`, { timeout: 8000 })
}

export async function postGuestbook(payload) {
  return apiFetch('/v1/guestbook', {
    method: 'POST',
    headers: visitorHeaders(),
    body: payload,
    timeout: 10000,
  })
}

export async function reportComment(commentId, reason = 'other') {
  return apiFetch('/v1/reports', {
    method: 'POST',
    headers: visitorHeaders(),
    body: { commentId, reason },
  })
}

// ---- Visitor identity ------------------------------------------------------

export function resolveApiUrl(path) {
  if (!path) return ''
  if (/^(https?:)?\/\//.test(path) || path.startsWith('data:')) return path
  return apiBase() + path
}

export async function fetchVisitorMe() {
  return apiFetch('/v1/visitor/me', { timeout: 6000 })
}

export async function updateVisitorProfile(patch) {
  return apiFetch('/v1/visitor/me', { method: 'PATCH', body: patch, timeout: 8000 })
}

export async function logoutVisitor() {
  return apiFetch('/v1/visitor/logout', { method: 'POST', body: {}, timeout: 6000 })
}

export async function requestVerification(email, { displayName = '', locale = 'en', notify } = {}) {
  const body = { email, displayName, locale }
  if (notify) body.notify = notify
  return apiFetch('/v1/visitors/request-verification', { method: 'POST', body, timeout: 8000 })
}

export async function fetchVerifyPreview(token) {
  return apiFetch(`/v1/visitors/verify-preview?token=${encodeURIComponent(token)}`, { timeout: 8000 })
}

export async function confirmVerify(token) {
  return apiFetch('/v1/visitors/verify', { method: 'POST', body: { token }, timeout: 8000 })
}

export async function deleteVisitorAccount() {
  return apiFetch('/v1/visitor/me', { method: 'DELETE', timeout: 8000 })
}

export async function exportVisitorData() {
  const response = await fetch(apiBase() + '/v1/visitor/export', {
    credentials: 'include',
    headers: { Accept: 'application/json' },
  })
  if (!response.ok) throw new InsightsError(response.status, 'export_failed', '')
  return response.json()
}

// ---- Comment likes ---------------------------------------------------------

export async function setCommentLike(commentId, action) {
  return apiFetch(`/v1/comments/${encodeURIComponent(commentId)}/like`, {
    method: 'POST',
    headers: visitorHeaders(),
    body: { action },
    timeout: 8000,
  })
}

// ---- Site owner mode -------------------------------------------------------

export async function fetchOwnerSession() {
  return apiFetch('/v1/owner/session', { timeout: 6000 })
}

export async function exchangeOwnerCode(code) {
  return apiFetch('/v1/owner/exchange', { method: 'POST', body: { code }, timeout: 8000 })
}

export async function logoutOwner() {
  return apiFetch('/v1/owner/logout', { method: 'POST', body: {}, timeout: 6000 })
}

export async function postOwnerComment(payload) {
  return apiFetch('/v1/owner/comments', { method: 'POST', body: payload, timeout: 10000 })
}

export async function editOwnerComment(commentId, body) {
  return apiFetch(`/v1/owner/comments/${encodeURIComponent(commentId)}`, { method: 'PATCH', body: { body }, timeout: 8000 })
}

export async function deleteOwnerComment(commentId) {
  return apiFetch(`/v1/owner/comments/${encodeURIComponent(commentId)}`, { method: 'DELETE', timeout: 8000 })
}

export async function pinOwnerComment(commentId, pinned) {
  return apiFetch(`/v1/owner/comments/${encodeURIComponent(commentId)}/pin`, { method: 'POST', body: { pinned }, timeout: 8000 })
}

// ---- Page view tracker -----------------------------------------------------

function externalReferrerHost() {
  try {
    if (!document.referrer) return ''
    const url = new URL(document.referrer)
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return ''
    const host = url.hostname.toLowerCase().replace(/^www\./, '')
    if (host === 'billw.top') return ''
    return host
  } catch {
    return ''
  }
}

function resolveRoutePage(route) {
  const path = route.path || '/'
  if (route.name === 'essay-en' || route.name === 'essay-zh') {
    const language = route.name === 'essay-zh' ? 'zh' : 'en'
    const essay = findEssay(route.params.slug, language)
    if (!essay) return null
    return { path, articleId: essay.translationGroup, language }
  }
  const fixed = {
    '/': 'en',
    '/essays': 'en',
    '/guestbook': 'en',
    '/guestbook/zh': 'zh',
    '/privacy': 'en',
    '/privacy/zh': 'zh',
    '/copyright': 'en',
    '/copyright/zh': 'zh',
  }
  if (Object.prototype.hasOwnProperty.call(fixed, path)) return { path, language: fixed[path] }
  return null
}

function sendPageView(info, navigation, referrerHost) {
  const body = {
    eventId: uuid(),
    path: info.path,
    language: info.language,
    navigation,
  }
  if (info.articleId) body.articleId = info.articleId
  if (navigation === 'load' && referrerHost) body.referrerHost = referrerHost
  const visitorId = getVisitorId()
  const attempt = (retried) => {
    apiFetch('/v1/events/pageview', {
      method: 'POST',
      headers: { 'X-Visitor-Id': visitorId, 'X-BillW-Client': '1' },
      body,
      timeout: 4000,
      keepalive: true,
    }).catch((error) => {
      // At most one retry, reusing the same eventId for idempotency.
      if (!retried && (error.code === 'network_error' || error.code === 'timeout')) {
        setTimeout(() => attempt(true), 800)
      }
    })
  }
  attempt(false)
}

// initAnalytics counts one valid page view per navigation after the page has
// been visible for one second. SPA transitions, refresh and back/forward all
// flow through router.afterEach.
export function initAnalytics(router) {
  if (!isAnalyticsEnabled() || typeof document === 'undefined') return
  const initialReferrer = externalReferrerHost()
  let firstNavigation = true
  let pending = null

  function disarm() {
    if (pending?.timer) {
      clearTimeout(pending.timer)
      pending.timer = null
    }
  }

  function arm() {
    if (!pending || pending.timer || document.visibilityState !== 'visible') return
    pending.timer = setTimeout(() => {
      const current = pending
      pending = null
      if (current) sendPageView(current.info, current.navigation, current.referrer)
    }, 1000)
  }

  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') arm()
    else disarm()
  })

  router.afterEach((to, from) => {
    // In-page jumps (table of contents, section links) keep the same path and
    // must not count as a second page view.
    if (from?.matched?.length && to.path === from.path) return
    disarm()
    const info = resolveRoutePage(to)
    if (!info) {
      pending = null
      return
    }
    const navigation = firstNavigation ? 'load' : 'spa'
    firstNavigation = false
    pending = {
      info,
      navigation,
      referrer: navigation === 'load' ? initialReferrer : '',
      timer: null,
    }
    arm()
  })
}
