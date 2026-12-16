import { useSyncExternalStore } from 'react'

export type ThemeMode = 'light' | 'dark' | 'system'
export type ResolvedTheme = 'light' | 'dark'

const STORAGE_KEY = 'theme'

function readStoredTheme(): ThemeMode {
  try {
    const value = localStorage.getItem(STORAGE_KEY)
    if (value === 'light' || value === 'dark' || value === 'system') return value
  } catch {
    // 隐私模式或测试环境可能禁止访问 localStorage
  }
  return 'system'
}

function systemPrefersDark(): boolean {
  return (
    typeof window !== 'undefined' &&
    Boolean(window.matchMedia?.('(prefers-color-scheme: dark)').matches)
  )
}

export function resolveTheme(mode: ThemeMode): ResolvedTheme {
  if (mode === 'dark') return 'dark'
  if (mode === 'light') return 'light'
  return systemPrefersDark() ? 'dark' : 'light'
}

function applyTheme(mode: ThemeMode) {
  if (typeof document === 'undefined') return
  document.documentElement.classList.toggle('dark', resolveTheme(mode) === 'dark')
}

let currentTheme: ThemeMode = readStoredTheme()
const listeners = new Set<() => void>()
let mediaListenerBound = false

function bindSystemMediaListener() {
  if (mediaListenerBound || typeof window === 'undefined' || !window.matchMedia) return
  mediaListenerBound = true
  const mql = window.matchMedia('(prefers-color-scheme: dark)')
  const onChange = () => {
    if (currentTheme === 'system') {
      applyTheme('system')
      listeners.forEach((l) => l())
    }
  }
  mql.addEventListener?.('change', onChange)
}

function subscribe(listener: () => void) {
  bindSystemMediaListener()
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function initTheme() {
  currentTheme = readStoredTheme()
  applyTheme(currentTheme)
  bindSystemMediaListener()
}

export function setThemeMode(mode: ThemeMode) {
  currentTheme = mode
  try {
    localStorage.setItem(STORAGE_KEY, mode)
  } catch {
    // 忽略存储受限
  }
  applyTheme(mode)
  listeners.forEach((l) => l())
}

export function useAppTheme() {
  const theme = useSyncExternalStore(
    subscribe,
    () => currentTheme,
    () => 'system' as ThemeMode,
  )
  return {
    theme,
    resolvedTheme: resolveTheme(theme),
    setTheme: setThemeMode,
  }
}
