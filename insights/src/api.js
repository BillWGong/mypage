import { reactive } from 'vue'

export class ApiError extends Error {
  constructor(status, code, message) {
    super(message || code || 'request_failed')
    this.status = status
    this.code = code || 'request_failed'
  }
}

export const auth = reactive({ user: null, csrf: '', loaded: false })
let csrfToken = ''
let unauthorizedHandler = null

export function setUnauthorizedHandler(fn) {
  unauthorizedHandler = fn
}

function updateCsrf(token) {
  csrfToken = token || ''
  auth.csrf = csrfToken
}

export async function api(path, { method = 'GET', body, timeout = 15000 } = {}) {
  const headers = { Accept: 'application/json' }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  if (method !== 'GET' && csrfToken) headers['X-CSRF-Token'] = csrfToken
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeout)
  let response
  try {
    response = await fetch(path, {
      method,
      headers,
      credentials: 'same-origin',
      body: body !== undefined ? JSON.stringify(body) : undefined,
      signal: controller.signal,
    })
  } catch (error) {
    clearTimeout(timer)
    if (error?.name === 'AbortError') throw new ApiError(0, 'timeout', 'Request timed out')
    throw new ApiError(0, 'network_error', 'Network error')
  }
  clearTimeout(timer)
  if (response.status === 401 && path !== '/api/auth/login') {
    auth.user = null
    updateCsrf('')
    unauthorizedHandler?.()
  }
  if (!response.ok) {
    let code = 'request_failed'
    let message = ''
    try {
      const payload = await response.json()
      code = payload?.error?.code || code
      message = payload?.error?.message || message
    } catch {}
    throw new ApiError(response.status, code, message)
  }
  if (response.status === 204) return null
  const type = response.headers.get('content-type') || ''
  if (type.includes('application/json')) return response.json()
  return response
}

// apiUpload sends multipart form data with the CSRF header (for attachments).
export async function apiUpload(path, formData, timeout = 60000) {
  const headers = { Accept: 'application/json' }
  if (csrfToken) headers['X-CSRF-Token'] = csrfToken
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeout)
  let response
  try {
    response = await fetch(path, { method: 'POST', headers, credentials: 'same-origin', body: formData, signal: controller.signal })
  } catch (error) {
    clearTimeout(timer)
    throw new ApiError(0, error?.name === 'AbortError' ? 'timeout' : 'network_error', 'Upload failed')
  }
  clearTimeout(timer)
  if (response.status === 401) {
    auth.user = null
    updateCsrf('')
    unauthorizedHandler?.()
  }
  let payload = null
  try {
    payload = await response.json()
  } catch {}
  if (!response.ok) throw new ApiError(response.status, payload?.error?.code || 'upload_failed', payload?.error?.message || 'Upload failed')
  return payload
}

export async function login(username, password) {
  const data = await api('/api/auth/login', { method: 'POST', body: { username, password } })
  auth.user = data.user
  auth.loaded = true
  updateCsrf(data.csrfToken)
  return data
}

export async function fetchMe() {
  try {
    const data = await api('/api/auth/me')
    auth.user = data.user
    updateCsrf(data.csrfToken)
    return true
  } catch {
    auth.user = null
    updateCsrf('')
    return false
  } finally {
    auth.loaded = true
  }
}

export async function logout() {
  try {
    if (csrfToken) await api('/api/auth/logout', { method: 'POST' })
  } catch {}
  auth.user = null
  updateCsrf('')
}

export function fileUrl(path) {
  return path
}

export async function downloadFile(path, fallbackName) {
  const headers = { Accept: '*/*' }
  if (csrfToken) headers['X-CSRF-Token'] = csrfToken
  const response = await fetch(path, { headers, credentials: 'same-origin' })
  if (!response.ok) throw new ApiError(response.status, 'download_failed', 'Download failed')
  const blob = await response.blob()
  let filename = fallbackName
  const disposition = response.headers.get('content-disposition') || ''
  const match = /filename="?([^";]+)"?/.exec(disposition)
  if (match) filename = match[1]
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}

// fileToBase64 converts a File to base64 (without the data URL prefix).
export function fileToBase64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const result = String(reader.result || '')
      const idx = result.indexOf(',')
      resolve(idx >= 0 ? result.slice(idx + 1) : result)
    }
    reader.onerror = () => reject(reader.error || new Error('read_failed'))
    reader.readAsDataURL(file)
  })
}
