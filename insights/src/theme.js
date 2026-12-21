export function readTheme() {
  try {
    const saved = localStorage.getItem('billw-insights-theme')
    if (saved === 'light' || saved === 'dark' || saved === 'system') return saved
  } catch {}
  return 'system'
}

export function applyTheme(preference) {
  const dark = preference === 'dark' || (preference === 'system' && window.matchMedia?.('(prefers-color-scheme: dark)').matches)
  document.documentElement.dataset.theme = dark ? 'dark' : 'light'
  document.documentElement.dataset.themePreference = preference
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', dark ? '#171816' : '#fbfaf8')
}

export function saveTheme(preference) {
  try {
    localStorage.setItem('billw-insights-theme', preference)
  } catch {}
  applyTheme(preference)
}
