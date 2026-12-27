import {
  LibraryIcon,
  MoonIcon,
  RefreshCwIcon,
  ScrollTextIcon,
  SettingsIcon,
  SunIcon,
} from 'lucide-react'
import { NavLink, Outlet } from 'react-router'

import { SyncNavStatus } from '@/components/SyncStatus'
import { Tip, TipProvider } from '@/components/Tip'
import { Button, buttonVariants } from '@/components/ui/button'
import { Toaster } from '@/components/ui/sonner'
import { useBelowBreakpoint } from '@/hooks/use-media-query'
import { useSettings } from '@/hooks/use-settings'
import { useLatestSyncRun } from '@/hooks/use-sync-runs'
import { cn } from '@/lib/utils'
import { useThemeStore } from '@/stores/theme'

const navItems = [
  { to: '/catalog', label: '目录', icon: LibraryIcon },
  { to: '/sync', label: '同步', icon: RefreshCwIcon },
  { to: '/logs', label: '日志', icon: ScrollTextIcon },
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

  return (
    <TipProvider>
      <div className="flex min-h-dvh flex-col bg-background pr-[env(safe-area-inset-right)] pl-[env(safe-area-inset-left)] text-foreground">
        {!isMobile && (
          <header className="sticky top-0 z-30 shrink-0 border-b bg-background/95 pt-[env(safe-area-inset-top)] backdrop-blur supports-[backdrop-filter]:bg-background/80">
            <div className="flex h-12 items-center gap-4 px-4">
              <span className="inline-flex items-center gap-2 font-semibold">
                <img src="/favicon.svg" alt="" aria-hidden="true" className="size-6 shrink-0" />
                Danfuse
              </span>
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
              <ThemeToggleButton />
            </div>
          </header>
        )}

        {/* 根容器按浏览器自然文档流滚动；移动端为固定底部 Tab Bar 与底部安全区预留留白 */}
        <main className={cn('min-w-0 flex-1', isMobile && 'pb-(--app-bottom-nav-h)')}>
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
    </TipProvider>
  )
}

function ThemeToggleButton() {
  const isDark = useThemeStore((s) => s.resolvedTheme === 'dark')
  const setTheme = useThemeStore((s) => s.setTheme)
  const label = isDark ? '切换为浅色' : '切换为深色'

  return (
    <Tip content={label}>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        className="ml-auto"
        aria-label={label}
        onClick={() => setTheme(isDark ? 'light' : 'dark')}
      >
        {isDark ? <SunIcon /> : <MoonIcon />}
      </Button>
    </Tip>
  )
}

function SourceAuthAlertDot({ className }: { className?: string }) {
  return (
    <Tip content="有远端弹幕源凭据疑似失效">
      <span
        role="img"
        aria-label="有远端弹幕源凭据疑似失效"
        className={cn('size-2 shrink-0 rounded-full bg-destructive', className)}
      />
    </Tip>
  )
}
