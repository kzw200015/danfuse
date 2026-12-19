import { useCallback, useSyncExternalStore } from 'react'

/** 与 Tailwind v4 默认断点对齐的语义化视口断点（单位 rem） */
export const BREAKPOINTS = {
  sm: 40,
  md: 48,
  lg: 64,
  xl: 80,
} as const

export type Breakpoint = keyof typeof BREAKPOINTS

/** 视口宽度小于指定断点的媒体查询表达式（与 Tailwind 断点严格互补） */
export const BELOW_BREAKPOINT_QUERY: Record<Breakpoint, string> = {
  sm: `(width < ${BREAKPOINTS.sm}rem)`,
  md: `(width < ${BREAKPOINTS.md}rem)`,
  lg: `(width < ${BREAKPOINTS.lg}rem)`,
  xl: `(width < ${BREAKPOINTS.xl}rem)`,
}

/**
 * 订阅浏览器媒体查询。jsdom 或无 matchMedia 环境返回 defaultValue（默认 false），避免影响现有桌面端测试。
 */
export function useMediaQuery(query: string, defaultValue = false) {
  const subscribe = useCallback(
    (onStoreChange: () => void) => {
      if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        return () => {}
      }
      const mql = window.matchMedia(query)
      mql.addEventListener('change', onStoreChange)
      return () => mql.removeEventListener('change', onStoreChange)
    },
    [query],
  )
  const getSnapshot = useCallback(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
      return defaultValue
    }
    return window.matchMedia(query).matches
  }, [query, defaultValue])
  const getServerSnapshot = useCallback(() => defaultValue, [defaultValue])

  return useSyncExternalStore(subscribe, getSnapshot, getServerSnapshot)
}

/** 视口宽度是否小于指定语义化断点（例如 'md' 为 < 768px） */
export function useBelowBreakpoint(breakpoint: Breakpoint): boolean {
  return useMediaQuery(BELOW_BREAKPOINT_QUERY[breakpoint])
}

/** 视口宽度是否达到指定语义化断点（例如 'md' 为 >= 768px） */
export function useMinBreakpoint(breakpoint: Breakpoint): boolean {
  return !useBelowBreakpoint(breakpoint)
}
