import { useState, type ComponentProps, type ReactElement, type ReactNode } from 'react'
import { XIcon } from 'lucide-react'

import { Tip, TipScope } from '@/components/Tip'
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
  /** 触发元素的桌面端悬停提示 */
  triggerTip?: ReactNode
  /** 弹层标题，同时用作无障碍名称 */
  title: ReactNode
  children: ReactNode | ((controls: { close: () => void }) => ReactNode)
  open?: boolean
  onOpenChange?: (open: boolean) => void
  align?: ComponentProps<typeof PopoverContent>['align']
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
  triggerTip,
  title,
  children,
  open,
  onOpenChange,
  align = 'center',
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
  const content =
    typeof children === 'function' ? children({ close: () => handleOpenChange(false) }) : children

  if (isMobile) {
    return (
      <Sheet open={isOpen} onOpenChange={handleOpenChange}>
        <SheetTrigger render={trigger} />
        <SheetContent
          side="bottom"
          showCloseButton={false}
          className="max-h-[85dvh] gap-0 rounded-t-xl p-0 pb-[env(safe-area-inset-bottom)]"
        >
          <TipScope>
            <SheetHeader className="shrink-0 flex-row items-center justify-between gap-2 border-b px-4 py-3">
              <SheetTitle>{title}</SheetTitle>
              <SheetClose render={<Button variant="ghost" size="icon-sm" aria-label="关闭" />}>
                <XIcon />
              </SheetClose>
            </SheetHeader>
            <div className={cn('min-h-0 flex-1 overflow-y-auto px-4 py-3', sheetBodyClassName)}>
              {content}
            </div>
          </TipScope>
        </SheetContent>
      </Sheet>
    )
  }

  return (
    <Popover open={isOpen} onOpenChange={handleOpenChange}>
      <Tip content={triggerTip}>
        <PopoverTrigger render={trigger} />
      </Tip>
      <PopoverContent align={align} anchor={anchor} className={popoverClassName}>
        <TipScope>
          <PopoverHeader>
            <PopoverTitle>{title}</PopoverTitle>
          </PopoverHeader>
          {content}
        </TipScope>
      </PopoverContent>
    </Popover>
  )
}
