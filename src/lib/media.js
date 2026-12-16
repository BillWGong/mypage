// Older WebKit exposes only the legacy MediaQueryList listener API.
export function mediaQuery(query) {
  return window.matchMedia ? window.matchMedia(query) : { matches: false }
}

export function listenMedia(media, handler) {
  if (media.addEventListener) {
    media.addEventListener('change', handler)
    return () => media.removeEventListener('change', handler)
  }
  media.addListener?.(handler)
  return () => media.removeListener?.(handler)
}
