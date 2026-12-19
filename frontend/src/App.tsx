import {
  LibraryIcon,
  PanelLeftCloseIcon,
  PanelLeftIcon,
  PanelLeftOpenIcon,
  RefreshCwIcon,
  SettingsIcon,
  ShieldBanIcon,
} from 'lucide-react'
import { NavLink, Outlet, useMatch } from 'react-router'

import { SyncNavStatus } from '@/components/SyncStatus'
import { Button, buttonVariants } from '@/components/ui/button'
import { Toaster } from '@/components/ui/sonner'
import { useBelowBreakpoint, useMinBreakpoint } from '@/hooks/use-media-query'
import { useSettings } from '@/hooks/use-settings'
import { useLatestSyncRun } from '@/hooks/use-sync-runs'
import { cn } from '@/lib/utils'
import { useLayoutStore } from '@/stores/layout'

const navItems = [
  { to: '/catalog', label: '目录', icon: LibraryIcon },
  { to: '/sync', label: '同步', icon: RefreshCwIcon },
  { to: '/blocked-words', label: '屏蔽词', icon: ShieldBanIcon },
  { to: '/settings', label: '设置', icon: SettingsIcon },
] as const

export default function App() {
  // 同步状态挂在"同步"导航项上，在这里轮询，不切换页面也能看到；设置在此预热，进入目录面板时已有能力与扩展名清单
  const latestRun = useLatestSyncRun()
  const { data: settings } = useSettings()
  const hasInvalidSourceAuth = Boolean(
    settings?.sources.some((source) => source.auth?.health === 'invalid'),
  )
  const isMobile = useBelowBreakpoint('md')
  const isDesktopXl = useMinBreakpoint('xl')
  const isCatalog = Boolean(useMatch('/catalog/*'))
  const hasCatalogSeries = Boolean(useMatch('/catalog/:seriesId/*'))
  const desktopSidebarOpen = useLayoutStore((s) => s.desktopSidebarOpen)
  const toggleDesktopSidebar = useLayoutStore((s) => s.toggleDesktopSidebar)
  const drawerOpen = useLayoutStore((s) => s.drawerOpen)
  const setDrawerOpen = useLayoutStore((s) => s.setDrawerOpen)

  return (
    <div className="flex min-h-dvh flex-col bg-background pr-[env(safe-area-inset-right)] pl-[env(safe-area-inset-left)] text-foreground">
      {!isMobile && (
        <header className="sticky top-0 z-30 shrink-0 border-b bg-background/95 pt-[env(safe-area-inset-top)] backdrop-blur supports-[backdrop-filter]:bg-background/80">
          <div className="flex h-12 items-center gap-4 px-4">
            <div className="flex items-center gap-2">
              {isCatalog && isDesktopXl && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  aria-label={desktopSidebarOpen ? '收起剧列表' : '展开剧列表'}
                  title={desktopSidebarOpen ? '收起剧列表' : '展开剧列表'}
                  aria-expanded={desktopSidebarOpen}
                  onClick={toggleDesktopSidebar}
                >
                  {desktopSidebarOpen ? <PanelLeftCloseIcon /> : <PanelLeftOpenIcon />}
                </Button>
              )}
              {isCatalog && !isDesktopXl && hasCatalogSeries && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  aria-label={drawerOpen ? '关闭剧列表' : '打开剧列表'}
                  title={drawerOpen ? '关闭剧列表' : '打开剧列表'}
                  aria-expanded={drawerOpen}
                  onClick={() => setDrawerOpen(!drawerOpen)}
                >
                  <PanelLeftIcon />
                </Button>
              )}
              <span className="font-semibold">Danfuse</span>
            </div>
            <nav aria-label="主导航" className="flex items-center gap-1">
              {navItems.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  className={({ isActive }) =>
                    cn(buttonVariants({ variant: 'ghost', size: 'sm' }), isActive && 'bg-muted')
                  }
                >
                  {item.label}
                  {item.to === '/sync' && <SyncNavStatus run={latestRun} />}
                  {item.to === '/settings' && hasInvalidSourceAuth && <SourceAuthAlertDot />}
                </NavLink>
              ))}
            </nav>
          </div>
        </header>
      )}

      {/* 根容器按浏览器自然文档流滚动；移动端为固定底部 Tab Bar 与底部安全区预留留白 */}
      <main
        className={cn(
          'min-w-0 flex-1',
          isMobile && 'pb-[calc(3.5rem+env(safe-area-inset-bottom))]',
        )}
      >
        <Outlet />
      </main>

      {isMobile && (
        <nav
          aria-label="底部导航"
          className="fixed inset-x-0 bottom-0 z-40 flex items-stretch border-t bg-background/95 pr-[env(safe-area-inset-right)] pb-[env(safe-area-inset-bottom)] pl-[env(safe-area-inset-left)] backdrop-blur supports-[backdrop-filter]:bg-background/80"
        >
          {navItems.map((item) => {
            const Icon = item.icon
            return (
              <NavLink
                key={item.to}
                to={item.to}
                className={({ isActive }) =>
                  cn(
                    'relative flex h-14 flex-1 flex-col items-center justify-center gap-0.5 px-1 text-xs transition-colors',
                    isActive
                      ? 'font-medium text-foreground'
                      : 'text-muted-foreground hover:text-foreground',
                  )
                }
              >
                <Icon className="size-5" aria-hidden="true" />
                <span className="inline-flex items-center gap-1 leading-none">
                  {item.label}
                  {item.to === '/sync' && <SyncNavStatus run={latestRun} />}
                </span>
                {item.to === '/settings' && hasInvalidSourceAuth && (
                  <SourceAuthAlertDot className="absolute top-2 left-[calc(50%+0.55rem)]" />
                )}
              </NavLink>
            )
          })}
        </nav>
      )}

      <Toaster richColors />
    </div>
  )
}

function SourceAuthAlertDot({ className }: { className?: string }) {
  return (
    <span
      role="img"
      aria-label="有远端弹幕源凭据疑似失效"
      title="有远端弹幕源凭据疑似失效"
      className={cn('size-2 shrink-0 rounded-full bg-destructive', className)}
    />
  )
}
