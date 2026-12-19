import { create } from 'zustand'
import { persist } from 'zustand/middleware'

const DESKTOP_SIDEBAR_STORAGE_KEY = 'catalog-sidebar-open'

interface LayoutState {
  /** 宽屏桌面（>= xl）左栏剧列表是否固定展开（持久化至 localStorage） */
  desktopSidebarOpen: boolean
  /** 左侧剧列表抽屉是否打开 */
  drawerOpen: boolean
  toggleDesktopSidebar: () => void
  setDrawerOpen: (open: boolean) => void
}

export const useLayoutStore = create<LayoutState>()(
  persist(
    (set) => ({
      desktopSidebarOpen: true,
      drawerOpen: false,
      toggleDesktopSidebar: () =>
        set((state) => {
          const next = !state.desktopSidebarOpen
          return {
            desktopSidebarOpen: next,
            drawerOpen: next ? false : state.drawerOpen,
          }
        }),
      setDrawerOpen: (open) => set({ drawerOpen: open }),
    }),
    {
      name: DESKTOP_SIDEBAR_STORAGE_KEY,
      partialize: (state) => ({ desktopSidebarOpen: state.desktopSidebarOpen }),
      // rehydrate 时从持久化值恢复偏好（存储为空则复位为默认展开），并重置临时抽屉态
      merge: (persistedState, currentState) => {
        const persisted = persistedState as
          | Partial<Pick<LayoutState, 'desktopSidebarOpen'>>
          | undefined
        return {
          ...currentState,
          desktopSidebarOpen:
            typeof persisted?.desktopSidebarOpen === 'boolean'
              ? persisted.desktopSidebarOpen
              : true,
          drawerOpen: false,
        }
      },
    },
  ),
)

/** 在应用启动时同步持久化布局偏好并重置临时抽屉状态 */
export function initLayout() {
  void useLayoutStore.persist.rehydrate()
}
