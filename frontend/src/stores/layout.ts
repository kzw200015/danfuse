import { create } from 'zustand'

const DESKTOP_SIDEBAR_STORAGE_KEY = 'catalog-sidebar-open'

function readStoredDesktopSidebarOpen(): boolean {
  try {
    const value = localStorage.getItem(DESKTOP_SIDEBAR_STORAGE_KEY)
    if (value === 'false') return false
    if (value === 'true') return true
  } catch {
    // 隐私模式或存储受限时安全回退为默认展开
  }
  return true
}

function writeStoredDesktopSidebarOpen(open: boolean) {
  try {
    localStorage.setItem(DESKTOP_SIDEBAR_STORAGE_KEY, String(open))
  } catch {
    // 忽略存储受限
  }
}

interface LayoutState {
  /** 宽屏桌面（>= xl）左栏剧列表是否固定展开（持久化至 localStorage） */
  desktopSidebarOpen: boolean
  /** 左侧剧列表抽屉是否打开 */
  drawerOpen: boolean
  /** 剧列表垂直滚动位置，用于在固定列与抽屉间切换或重开抽屉时恢复 */
  seriesListScrollTop: number
  /** 待聚焦搜索框标记（由 "/" 快捷键唤出抽屉时置为 true，聚焦后清零） */
  pendingSearchFocus: boolean
  setDesktopSidebarOpen: (open: boolean) => void
  toggleDesktopSidebar: () => void
  setDrawerOpen: (open: boolean) => void
  openDrawerForSearch: () => void
  consumeSearchFocus: () => void
  setSeriesListScrollTop: (scrollTop: number) => void
}

export const useLayoutStore = create<LayoutState>((set) => ({
  desktopSidebarOpen: readStoredDesktopSidebarOpen(),
  drawerOpen: false,
  seriesListScrollTop: 0,
  pendingSearchFocus: false,
  setDesktopSidebarOpen: (open) => {
    writeStoredDesktopSidebarOpen(open)
    set((state) => ({
      desktopSidebarOpen: open,
      drawerOpen: open ? false : state.drawerOpen,
    }))
  },
  toggleDesktopSidebar: () =>
    set((state) => {
      const next = !state.desktopSidebarOpen
      writeStoredDesktopSidebarOpen(next)
      return {
        desktopSidebarOpen: next,
        drawerOpen: next ? false : state.drawerOpen,
      }
    }),
  setDrawerOpen: (open) =>
    set((state) => ({
      drawerOpen: open,
      pendingSearchFocus: open ? state.pendingSearchFocus : false,
    })),
  openDrawerForSearch: () => set({ drawerOpen: true, pendingSearchFocus: true }),
  consumeSearchFocus: () => set({ pendingSearchFocus: false }),
  setSeriesListScrollTop: (scrollTop) => set({ seriesListScrollTop: scrollTop }),
}))

/** 在应用启动时同步持久化布局偏好并重置临时抽屉与滚动状态 */
export function initLayout() {
  useLayoutStore.setState({
    desktopSidebarOpen: readStoredDesktopSidebarOpen(),
    drawerOpen: false,
    seriesListScrollTop: 0,
    pendingSearchFocus: false,
  })
}
