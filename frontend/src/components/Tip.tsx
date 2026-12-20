import type { ComponentProps, ReactElement, ReactNode } from 'react'

import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'

/**
 * 轻量悬停提示：基于 Base UI Tooltip（全局默认 200ms 延迟，相邻元素平滑即时切换，触屏轻点不误弹）。
 * content 为空时直接透传子元素，不产生额外包裹节点。
 */
export function Tip({
  content,
  side,
  align,
  children,
}: {
  content: ReactNode
  side?: ComponentProps<typeof TooltipContent>['side']
  align?: ComponentProps<typeof TooltipContent>['align']
  children: ReactElement
}) {
  if (!content) return children
  return (
    <Tooltip>
      <TooltipTrigger render={children} />
      <TooltipContent side={side} align={align}>
        {content}
      </TooltipContent>
    </Tooltip>
  )
}
