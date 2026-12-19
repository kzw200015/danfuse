import { useState, type ComponentProps, type ReactElement, type ReactNode } from 'react'
import { XIcon } from 'lucide-react'

import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet'
import { useBelowBreakpoint } from '@/hooks/use-media-query'
import { cn } from '@/lib/utils'

export interface ResponsivePopoverProps {
  /** 触发元素（透传给 Base UI Trigger 的 render 属性） */
  trigger: ReactElement
  /** 弹层标题，同时用作无障碍名称 */
  title: ReactNode
  children: ReactNode
  open?: boolean
  onOpenChange?: (open: boolean) => void
  align?: ComponentProps<typeof PopoverContent>['align']
  side?: ComponentProps<typeof PopoverContent>['side']
  sideOffset?: ComponentProps<typeof PopoverContent>['sideOffset']
  anchor?: ComponentProps<typeof PopoverContent>['anchor']
  popoverClassName?: string
  sheetBodyClassName?: string
}

/**
 * 响应式长内容弹层：桌面与平板（>= md）渲染为 Popover，移动端（< md）切换为底部抽屉并适配底部安全区。
 * 非受控开关状态保存在外层，窗口跨越 md 断点时不会意外关闭。
 */
export function ResponsivePopover({
  trigger,
  title,
  children,
  open,
  onOpenChange,
  align = 'center',
  side = 'bottom',
  sideOffset = 4,
  anchor,
  popoverClassName,
  sheetBodyClassName,
}: ResponsivePopoverProps) {
  const isMobile = useBelowBreakpoint('md')
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false)
  const isOpen = open ?? uncontrolledOpen
  const handleOpenChange = (next: boolean) => {
    if (open === undefined) setUncontrolledOpen(next)
    onOpenChange?.(next)
  }

  if (isMobile) {
    return (
      <Sheet open={isOpen} onOpenChange={handleOpenChange}>
        <SheetTrigger render={trigger} />
        <SheetContent
          side="bottom"
          showCloseButton={false}
          className="max-h-[85dvh] gap-0 rounded-t-xl p-0 pb-[env(safe-area-inset-bottom)]"
        >
          <SheetHeader className="shrink-0 flex-row items-center justify-between gap-2 border-b px-4 py-3">
            <SheetTitle>{title}</SheetTitle>
            <SheetClose render={<Button variant="ghost" size="icon-sm" aria-label="关闭" />}>
              <XIcon />
            </SheetClose>
          </SheetHeader>
          <div className={cn('min-h-0 flex-1 overflow-y-auto px-4 py-3', sheetBodyClassName)}>
            {children}
          </div>
        </SheetContent>
      </Sheet>
    )
  }

  return (
    <Popover open={isOpen} onOpenChange={handleOpenChange}>
      <PopoverTrigger render={trigger} />
      <PopoverContent
        align={align}
        side={side}
        sideOffset={sideOffset}
        anchor={anchor}
        className={popoverClassName}
      >
        <PopoverHeader>
          <PopoverTitle>{title}</PopoverTitle>
        </PopoverHeader>
        {children}
      </PopoverContent>
    </Popover>
  )
}
