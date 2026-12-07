export const DEFAULT_THEME_COLOR = '#38bdf8'

export function normalizeThemeColor(value, fallback = DEFAULT_THEME_COLOR) {
  const text = String(value || '').trim()
  if (/^#[0-9a-f]{6}$/i.test(text)) return text.toLowerCase()
  if (/^#[0-9a-f]{3}$/i.test(text)) {
    return `#${text.slice(1).split('').map(char => char + char).join('')}`.toLowerCase()
  }
  return fallback
}

export function applySiteTheme(theme, site) {
  const configured = site?.theme || 'system'
  const dark = configured === 'dark' || (configured === 'system' && matchMedia('(prefers-color-scheme: dark)').matches)
  theme.global.name.value = dark ? 'openPanelDark' : 'openPanelLight'
}
