import { reactive } from 'vue'
import {
  fetchOwnerSession,
  fetchVisitorMe,
  resolveApiUrl,
} from './insights'

// Shared client-side identity state. The real authority is always the server:
// `visitor` and `owner` are only used to personalise the UI and every write is
// re-checked server-side.
export const identity = reactive({
  loaded: false,
  loading: null,
  visitor: null,
  owner: false,
  ownerProfile: { displayName: 'BillW Gong', avatarUrl: '/v1/avatars/owner' },
  ownerExpiresAt: 0,
})

export function loadIdentity(force = false) {
  if (typeof window === 'undefined') return Promise.resolve(identity)
  if (identity.loaded && !force) return Promise.resolve(identity)
  if (identity.loading && !force) return identity.loading
  identity.loading = Promise.all([
    fetchVisitorMe().catch(() => null),
    fetchOwnerSession().catch(() => null),
  ]).then(([visitorData, ownerData]) => {
    identity.visitor = visitorData?.visitor || null
    if (ownerData?.owner) {
      identity.owner = true
      identity.ownerProfile = ownerData.ownerProfile || identity.ownerProfile
      identity.ownerExpiresAt = ownerData.expiresAt || 0
    } else {
      identity.owner = false
      identity.ownerExpiresAt = 0
    }
    identity.loaded = true
    identity.loading = null
    return identity
  })
  return identity.loading
}

export function setVisitor(visitor) {
  identity.visitor = visitor || null
}

export function setOwner(owner, profile, expiresAt) {
  identity.owner = Boolean(owner)
  if (profile && typeof profile.displayName === 'string') {
    identity.ownerProfile = {
      displayName: profile.displayName,
      avatarUrl: profile.avatarUrl || '/v1/avatars/owner',
    }
  }
  identity.ownerExpiresAt = expiresAt || 0
}

export function clearOwner() {
  identity.owner = false
  identity.ownerExpiresAt = 0
}

export function avatarUrl(item) {
  const raw = item?.avatarUrl
  if (!raw) return resolveApiUrl('/v1/avatars/default')
  return resolveApiUrl(raw)
}

export function visitorAvatarUrl(visitor) {
  if (!visitor?.avatarUrl) return resolveApiUrl('/v1/avatars/default')
  return resolveApiUrl(visitor.avatarUrl)
}
