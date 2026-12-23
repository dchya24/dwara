import { useSyncExternalStore } from 'react'

export type Theme = 'dark' | 'light'

const KEY = 'dwara-theme'
const subs = new Set<() => void>()

function detect(): Theme {
  try {
    const saved = localStorage.getItem(KEY)
    if (saved === 'light' || saved === 'dark') return saved
  } catch {}
  return matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
}

let current: Theme = detect()

function apply(next: Theme) {
  current = next
  document.documentElement.dataset.theme = next
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', next === 'light' ? '#F4F1EA' : '#111315')
  subs.forEach((f) => f())
}

apply(current)

matchMedia('(prefers-color-scheme: light)').addEventListener('change', (e) => {
  try {
    if (localStorage.getItem(KEY)) return
  } catch {}
  apply(e.matches ? 'light' : 'dark')
})

window.addEventListener('storage', (e) => {
  if (e.key === KEY && (e.newValue === 'light' || e.newValue === 'dark')) apply(e.newValue)
})

export function setTheme(next: Theme) {
  try {
    localStorage.setItem(KEY, next)
  } catch {}
  apply(next)
}

export function toggleTheme() {
  setTheme(current === 'dark' ? 'light' : 'dark')
}

export function useTheme(): Theme {
  return useSyncExternalStore((f) => { subs.add(f); return () => { subs.delete(f) } }, () => current)
}

export function ThemeToggle() {
  const theme = useTheme()
  const dark = theme === 'dark'
  return (
    <button type="button" className="icon-btn" onClick={toggleTheme}
      title={dark ? 'Mode terang' : 'Mode gelap'}
      aria-label={dark ? 'Ganti ke mode terang' : 'Ganti ke mode gelap'}>
      {dark ? (
        <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <circle cx="12" cy="12" r="4" />
          <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" />
        </svg>
      ) : (
        <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z" />
        </svg>
      )}
    </button>
  )
}
