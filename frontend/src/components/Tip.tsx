import { createContext, useContext, useState, type ReactElement, type ReactNode } from 'react'

import {
  createTooltipHandle,
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
  type TooltipHandle,
} from '@/components/ui/tooltip'

const TipHandleContext = createContext<TooltipHandle<ReactNode> | null>(null)

/**
 * 在当前 PortalContext 内共享单个 Base UI Tooltip Root + Portal（Detached Triggers），
 * 避免弹幕列表、日志列表与剧列表按行数挂载成百上千套独立 TooltipStore；
 * 嵌套于 Dialog / Sheet / Popover 等弹层内时可保持在父级 PortalContext 下，避免被遮挡或标为 aria-hidden。
 */
export function TipScope({ children }: { children: ReactNode }) {
  const [handle] = useState(() => createTooltipHandle<ReactNode>())
  return (
    <>
      <TipHandleContext value={handle}>{children}</TipHandleContext>
      <Tooltip handle={handle}>
        {({ payload }) => payload != null && <TooltipContent>{payload}</TooltipContent>}
      </Tooltip>
    </>
  )
}

/** 全站根级 Tooltip 延迟协调与共享 Tooltip Root。 */
export function TipProvider({ children }: { children: ReactNode }) {
  return (
    <TooltipProvider>
      <TipScope>{children}</TipScope>
    </TooltipProvider>
  )
}

/**
 * 轻量悬停提示：基于 Base UI Tooltip（全局默认 200ms 延迟，相邻元素平滑即时切换，触屏轻点不误弹）。
 * content 为空时直接透传子元素，不产生额外包裹节点。
 */
export function Tip({ content, children }: { content: ReactNode; children: ReactElement }) {
  const handle = useContext(TipHandleContext)
  if (!content) return children
  if (handle) {
    return <TooltipTrigger handle={handle} payload={content} render={children} />
  }
  return (
    <Tooltip>
      <TooltipTrigger render={children} />
      <TooltipContent>{content}</TooltipContent>
    </Tooltip>
  )
}
