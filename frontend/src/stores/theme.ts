import { create } from 'zustand'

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

function resolveTheme(mode: ThemeMode): ResolvedTheme {
  if (mode === 'dark') return 'dark'
  if (mode === 'light') return 'light'
  return systemPrefersDark() ? 'dark' : 'light'
}

function applyResolvedTheme(resolved: ResolvedTheme) {
  if (typeof document === 'undefined') return
  document.documentElement.classList.toggle('dark', resolved === 'dark')
}

interface ThemeState {
  theme: ThemeMode
  resolvedTheme: ResolvedTheme
  setTheme: (mode: ThemeMode) => void
}

export const useThemeStore = create<ThemeState>((set) => ({
  theme: 'system',
  resolvedTheme: 'light',
  setTheme: (mode) => {
    try {
      localStorage.setItem(STORAGE_KEY, mode)
    } catch {
      // 忽略存储受限
    }
    const resolved = resolveTheme(mode)
    applyResolvedTheme(resolved)
    set({ theme: mode, resolvedTheme: resolved })
  },
}))

let mediaListenerBound = false

/** 仅重置主题状态与 DOM 类名（供测试清理，不触碰 matchMedia 监听） */
export function resetTheme() {
  applyResolvedTheme('light')
  useThemeStore.setState({ theme: 'system', resolvedTheme: 'light' })
}

/** 在应用启动时同步一次持久化主题与系统配色监听，避免重复绑定 */
export function initTheme() {
  const mode = readStoredTheme()
  const resolved = resolveTheme(mode)
  applyResolvedTheme(resolved)
  useThemeStore.setState({ theme: mode, resolvedTheme: resolved })

  if (mediaListenerBound || typeof window === 'undefined' || !window.matchMedia) return
  mediaListenerBound = true
  const mql = window.matchMedia('(prefers-color-scheme: dark)')
  mql.addEventListener?.('change', (e) => {
    if (useThemeStore.getState().theme === 'system') {
      const next: ResolvedTheme = e.matches ? 'dark' : 'light'
      applyResolvedTheme(next)
      useThemeStore.setState({ resolvedTheme: next })
    }
  })
}
