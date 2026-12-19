import type { ReactNode } from 'react'

import { cn } from '@/lib/utils'

/** 单层粘性毛玻璃页头底座：统一处理顶部安全区、z-index、毛玻璃底色与 h-12 内层高度 */
export function StickyHeader({
  children,
  className,
  contentClassName,
}: {
  children: ReactNode
  className?: string
  contentClassName?: string
}) {
  return (
    <div
      className={cn(
        'sticky top-0 z-20 shrink-0 border-b bg-background/95 pt-[env(safe-area-inset-top)] backdrop-blur supports-[backdrop-filter]:bg-background/80',
        className,
      )}
    >
      <div className={cn('flex h-12 items-center gap-2', contentClassName)}>{children}</div>
    </div>
  )
}
