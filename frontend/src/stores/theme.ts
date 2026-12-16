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

export function resolveTheme(mode: ThemeMode): ResolvedTheme {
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
  syncFromSystem: () => void
}

const initialTheme = readStoredTheme()

export const useThemeStore = create<ThemeState>((set, get) => ({
  theme: initialTheme,
  resolvedTheme: resolveTheme(initialTheme),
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
  syncFromSystem: () => {
    const { theme } = get()
    const resolved = resolveTheme(theme)
    applyResolvedTheme(resolved)
    set({ resolvedTheme: resolved })
  },
}))

let mediaListenerBound = false

/** 在应用启动时同步一次持久化主题与系统配色监听，避免重复绑定 */
export function initTheme() {
  const mode = readStoredTheme()
  const resolved = resolveTheme(mode)
  applyResolvedTheme(resolved)
  useThemeStore.setState({ theme: mode, resolvedTheme: resolved })

  if (mediaListenerBound || typeof window === 'undefined' || !window.matchMedia) return
  mediaListenerBound = true
  const mql = window.matchMedia('(prefers-color-scheme: dark)')
  mql.addEventListener?.('change', () => {
    if (useThemeStore.getState().theme === 'system') {
      useThemeStore.getState().syncFromSystem()
    }
  })
}
